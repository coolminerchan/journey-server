package model

import (
	"strconv"
	"time"

	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// NextAt is an absolute Unix-second checkpoint, shared by online and offline
// recovery. Zero means recovery was paused at or above the level's natural cap.
type VitalityRecovery struct {
	NextAt int64 `json:"nextAt,omitempty"`
}

func (s *Player) vitalityRule() (int64, int64, bool) {
	if gdconf.GetGameplayRules() == nil || s.Item == nil || s.Item.ItemBaseInfo[10] == nil || s.Item.ItemBaseInfo[10].Num < 0 {
		return 0, 0, false
	}
	level := uint32(1)
	if basic, ok := db.GetGameBasic(s.UserId); ok {
		level = s.CurrentLevel(basic.Level)
	} else if s.GameplayLevel != nil {
		level = s.GameplayLevel.Level
	}
	row := gdconf.GetGameplayPlayerLevel(level)
	interval := gdconf.GetGlobalConfigConfigure("Player_Recover_Vitality_Second")
	if row == nil || row.PlayerVitality <= 0 || interval == nil || len(interval.Values) != 1 {
		return 0, 0, false
	}
	seconds, err := strconv.ParseInt(interval.Values[0], 10, 64)
	if err != nil || seconds < 1 || seconds > 86400 {
		return 0, 0, false
	}
	return int64(row.PlayerVitality), seconds, true
}

func (s *Player) VitalityRecoveryDue(now time.Time) bool {
	cap, _, ok := s.vitalityRule()
	if !ok {
		return false
	}
	if s.VitalityRecovery == nil {
		return true
	}
	if s.Item.ItemBaseInfo[10].Num >= cap {
		return s.VitalityRecovery.NextAt != 0
	}
	return s.VitalityRecovery.NextAt == 0 || now.Unix() >= s.VitalityRecovery.NextAt
}

// This is also called before ordinary save/snapshot commits. A spend followed
// immediately by logout therefore starts its clock even before the next tick.
func (s *Player) CheckpointVitalityClockAt(now time.Time) {
	cap, interval, ok := s.vitalityRule()
	if !ok {
		return
	}
	if s.VitalityRecovery == nil {
		anchor := now.Unix()
		// For a legacy save use only its actual local DB write timestamp,
		// never the source account recording's date or a client-supplied time.
		if s.VitalityLegacyAnchor > 0 && s.VitalityLegacyAnchor <= anchor {
			anchor = s.VitalityLegacyAnchor
		}
		s.VitalityRecovery = &VitalityRecovery{NextAt: anchor + interval}
	}
	if s.Item.ItemBaseInfo[10].Num >= cap {
		s.VitalityRecovery.NextAt = 0
	} else if s.VitalityRecovery.NextAt == 0 {
		s.VitalityRecovery.NextAt = now.Unix() + interval
	}
}

func (s *Player) RecoverVitalityAt(now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	cap, interval, ok := s.vitalityRule()
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if s.VitalityRecovery != nil && s.VitalityRecovery.NextAt < 0 {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	s.CheckpointVitalityClockAt(now)
	item, clock := s.Item.ItemBaseInfo[10], s.VitalityRecovery
	if item.Num >= cap || clock.NextAt == 0 || now.Unix() < clock.NextAt {
		return nil, nil, 1
	}
	gain := min(cap-item.Num, (now.Unix()-clock.NextAt)/interval+1)
	item.Num += gain
	if item.Num >= cap {
		clock.NextAt = 0
	} else {
		clock.NextAt += gain * interval
	}
	return nil, []*proto.ItemDetail{item.ItemDetail()}, 1
}
