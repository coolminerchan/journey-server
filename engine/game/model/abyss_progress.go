package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"time"
)

func abyssSnapshot(raw []byte) *proto.AbyssInfoRsp {
	out := &proto.AbyssInfoRsp{Status: 1, AbyssInfo: &proto.AbyssInfo{SeasonInfo: map[uint32]*proto.AbyssSeasonInfo{}}}
	if len(raw) > 0 {
		if pb.Unmarshal(raw, out) != nil || out.AbyssInfo == nil {
			return &proto.AbyssInfoRsp{Status: 1, AbyssInfo: &proto.AbyssInfo{SeasonInfo: map[uint32]*proto.AbyssSeasonInfo{}}}
		}
	}
	if out.AbyssInfo.SeasonInfo == nil {
		out.AbyssInfo.SeasonInfo = map[uint32]*proto.AbyssSeasonInfo{}
	}
	return out
}
func (s *Player) AbyssResponse(now time.Time) *proto.AbyssInfoRsp {
	h := s.GameplayState()
	out := abyssSnapshot(h.Abyss)
	local := abyssSnapshot(h.LocalAbyss)
	for id, season := range local.AbyssInfo.SeasonInfo {
		target := out.AbyssInfo.SeasonInfo[id]
		if target == nil {
			out.AbyssInfo.SeasonInfo[id] = pb.Clone(season).(*proto.AbyssSeasonInfo)
			continue
		}
		for mode, rows := range []map[uint32]*proto.AbyssDungeonInfo{season.DungeonInfo, season.DungeonInfo50, season.DungeonInfo0} {
			dst := target.DungeonInfo
			if mode == 1 {
				dst = target.DungeonInfo50
			}
			if mode == 2 {
				dst = target.DungeonInfo0
			}
			if dst == nil {
				dst = map[uint32]*proto.AbyssDungeonInfo{}
			}
			for dungeon, entry := range rows {
				if old := dst[dungeon]; old == nil || old.FinishTime == 0 || entry.FinishTime > 0 && entry.FinishTime < old.FinishTime {
					dst[dungeon] = pb.Clone(entry).(*proto.AbyssDungeonInfo)
				}
			}
			if mode == 0 {
				target.DungeonInfo = dst
			}
			if mode == 1 {
				target.DungeonInfo50 = dst
			}
			if mode == 2 {
				target.DungeonInfo0 = dst
			}
		}
	}
	s.appendManualAbyss(out)
	// Listing a configured season is not an assertion that any of its stages
	// were observed or cleared. Missing capture history stays empty.
	if c := gdconf.GetProgressionCatalog(); c != nil {
		for _, r := range c.Abyss.GetAbyssSeason().GetDatas() {
			if r.StartTime == "" && r.EndTime == "" && out.AbyssInfo.SeasonInfo[uint32(r.ID)] == nil {
				out.AbyssInfo.SeasonInfo[uint32(r.ID)] = &proto.AbyssSeasonInfo{SeasonId: uint32(r.ID)}
			}
		}
	}
	active := gdconf.CurrentAbyssSeason(now)
	out.InProgressSeasonId = active
	if active != 0 && out.AbyssInfo.SeasonInfo[active] == nil {
		out.AbyssInfo.SeasonInfo[active] = &proto.AbyssSeasonInfo{SeasonId: active}
	}
	out.AbyssInfo.PlayerId = s.UserId
	return out
}
func (s *Player) RecordAbyssCompletion(dungeon uint32, team *proto.Team, duration uint32, now time.Time, modes ...proto.AbyssRankType) {
	// The native client regards times below 0.1 seconds as incomplete. Do not
	// invent a positive result for missing, reversed or implausibly short timing.
	if duration < 100 {
		return
	}
	season := gdconf.AbyssSeasonForDungeon(dungeon, now)
	if season == 0 {
		return
	}
	h := s.GameplayState()
	mode := h.AbyssBonus
	if len(modes) > 0 {
		mode = modes[0]
	}
	local := abyssSnapshot(h.LocalAbyss)
	row := local.AbyssInfo.SeasonInfo[season]
	if row == nil {
		row = &proto.AbyssSeasonInfo{SeasonId: season}
		local.AbyssInfo.SeasonInfo[season] = row
	}
	entries := row.DungeonInfo
	if mode == 1 {
		entries = row.DungeonInfo50
	}
	if mode == 2 {
		entries = row.DungeonInfo0
	}
	if entries == nil {
		entries = map[uint32]*proto.AbyssDungeonInfo{}
	}
	old := entries[dungeon]
	if old == nil || old.FinishTime == 0 || duration > 0 && duration < old.FinishTime {
		entry := &proto.AbyssDungeonInfo{DungeonId: dungeon, FinishTime: duration, IsChallenge: mode == 3}
		if team != nil {
			entry.AbyssTeams = append(entry.AbyssTeams, pb.Clone(team).(*proto.Team))
		}
		entries[dungeon] = entry
	}
	if mode == 1 {
		row.DungeonInfo50 = entries
	} else if mode == 2 {
		row.DungeonInfo0 = entries
	} else {
		row.DungeonInfo = entries
	}
	h.LocalAbyss, _ = (pb.MarshalOptions{Deterministic: true}).Marshal(local)
	// The pass asks for one abyss clear. Star-based season rewards use
	// their own score calculation and must not be incremented here.
	s.recordActivityCountersAt(int32(proto.EAchieveCondition_EAchieveCondition_AbyssStar), dungeon, 1, now)
}
