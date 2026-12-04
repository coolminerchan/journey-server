package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
	"sort"
)

// Local positive evidence is separate from the complete official snapshot.
// In particular current world5 never implies that world3/4 were unlocked.
type WorldLevelProgress struct {
	Unlocked       []uint32          `json:"unlocked,omitempty"`
	ObservedActive []uint32          `json:"observedActive,omitempty"`
	Achieves       map[uint32]uint64 `json:"achieves,omitempty"`
}

// An explicit local correction is evidence of an administrator's decision,
// not a modified official snapshot or a record of clearing a dungeon.
type WorldLevelCorrection struct {
	Kind     string           `json:"kind"`
	OwnerUID uint32           `json:"owner_uid"`
	Unlocked []uint32         `json:"unlock_world_levels"`
	Achieves []*proto.Achieve `json:"achieves"`
	Note     string           `json:"note"`
}

func (s *Player) MergeWorldLevelCorrection(in *WorldLevelCorrection) {
	if in == nil || in.Kind != "user-authorized/manual" || in.OwnerUID != s.PlayerLabel() {
		return
	}
	out := *in
	out.Unlocked = slices.Clone(in.Unlocked)
	out.Achieves = nil
	for _, a := range in.Achieves {
		if a != nil {
			out.Achieves = append(out.Achieves, pb.Clone(a).(*proto.Achieve))
		}
	}
	s.WorldHistory().WorldLevelManual = &out
}

func (s *Player) worldLevelCorrection() *WorldLevelCorrection {
	m := s.WorldHistory().WorldLevelManual
	if m != nil && m.Kind == "user-authorized/manual" && m.OwnerUID == s.PlayerLabel() {
		return m
	}
	return nil
}

func (s *Player) MergeWorldLevelSnapshot(in *proto.WorldLevelAchieveListRsp) {
	if in != nil && in.Status == proto.StatusCode_StatusCode_Ok {
		s.WorldHistory().WorldLevel = pb.Clone(in).(*proto.WorldLevelAchieveListRsp)
	}
}

func (s *Player) KnownWorldLevelUnlocks() []uint32 {
	set := map[uint32]bool{}
	if manual := s.worldLevelCorrection(); manual != nil {
		for _, level := range manual.Unlocked {
			if level > 0 && gdconf.GetWorldLevelConfigure(level) != nil {
				set[level] = true
			}
		}
	}
	if raw := s.WorldHistory().WorldLevel; raw != nil {
		for _, level := range raw.UnlockWorldLevels {
			if level > 0 && gdconf.GetWorldLevelConfigure(level) != nil {
				set[level] = true
			}
		}
	}
	local := s.GetSceneModel().WorldLevelProgress
	if local != nil {
		for _, list := range [][]uint32{local.Unlocked, local.ObservedActive} {
			for _, level := range list {
				if level > 0 && gdconf.GetWorldLevelConfigure(level) != nil {
					set[level] = true
				}
			}
		}
	}
	// Only the actual active value is a known-use fact, not the intervening
	// levels. Preserve it when moving down to world0 without a captured list.
	if active := s.GetSceneModel().WorldLevel; active > 0 && gdconf.GetWorldLevelConfigure(active) != nil {
		set[active] = true
	}
	var out []uint32
	for level := range set {
		out = append(out, level)
	}
	slices.Sort(out)
	return out
}

func (s *Player) WorldLevelAchieveCount(id uint32) uint64 {
	rule := gdconf.GetAchieveConfigure(id)
	if rule == nil || rule.CountParam <= 0 {
		return 0
	}
	var count uint64
	if manual := s.worldLevelCorrection(); manual != nil {
		for _, a := range manual.Achieves {
			if a.GetAchieveId() == id {
				count = max(count, a.GetCount())
			}
		}
	}
	if raw := s.WorldHistory().WorldLevel; raw != nil {
		for _, a := range raw.Achieves {
			if a.GetAchieveId() == id {
				count = max(count, a.Count)
			}
		}
	}
	if local := s.GetSceneModel().WorldLevelProgress; local != nil {
		count = max(count, local.Achieves[id])
	}
	if rule.NewAchieveCondition == int32(proto.EAchieveCondition_EAchieveCondition_PlayerLv) {
		if s.GameplayLevel != nil {
			count = max(count, uint64(s.GameplayLevel.Level))
		} else if b, ok := db.GetGameBasic(s.UserId); ok {
			count = max(count, uint64(b.Level))
		}
	}
	return min(count, uint64(rule.CountParam))
}

func (s *Player) WorldLevelAchievements() []*proto.Achieve {
	ids := map[uint32]bool{}
	for _, level := range gdconf.GetWorldLevelConfigurations() {
		for _, c := range level.WorldLevelInfo {
			if c.AchieveID > 0 {
				ids[uint32(c.AchieveID)] = true
			}
		}
	}
	var out []*proto.Achieve
	for id := range ids {
		out = append(out, &proto.Achieve{AchieveId: id, Count: s.WorldLevelAchieveCount(id)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AchieveId < out[j].AchieveId })
	return out
}

func (s *Player) CanUnlockWorldLevel(level uint32) bool {
	cfg := gdconf.GetWorldLevelConfigure(level)
	if cfg == nil {
		return false
	}
	for _, c := range cfg.WorldLevelInfo {
		rule := gdconf.GetAchieveConfigure(uint32(c.AchieveID))
		if rule == nil || rule.CountParam <= 0 {
			return false
		}
		if s.WorldLevelAchieveCount(uint32(c.AchieveID)) < uint64(rule.CountParam) {
			return false
		}
	}
	return true
}

func (s *Player) localWorldLevel() *WorldLevelProgress {
	scene := s.GetSceneModel()
	if scene.WorldLevelProgress == nil {
		scene.WorldLevelProgress = &WorldLevelProgress{}
	}
	return scene.WorldLevelProgress
}

func (s *Player) UnlockWorldLevel(level uint32) proto.StatusCode {
	if gdconf.GetWorldLevelConfigure(level) == nil {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	if level == 0 || slices.Contains(s.KnownWorldLevelUnlocks(), level) {
		return proto.StatusCode_StatusCode_Ok
	}
	if !s.CanUnlockWorldLevel(level) {
		return proto.StatusCode_StatusCode_WorldLevelAchieveNotFinish
	}
	local := s.localWorldLevel()
	local.Unlocked = unionIDs(local.Unlocked, []uint32{level})
	s.SetActiveTime()
	return proto.StatusCode_StatusCode_Ok
}

func (s *Player) ChangeWorldLevel(level uint32) proto.StatusCode {
	if gdconf.GetWorldLevelConfigure(level) == nil {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	if level != 0 && !slices.Contains(s.KnownWorldLevelUnlocks(), level) {
		return proto.StatusCode_StatusCode_WorldLevelLocked
	}
	if s.GetSceneModel().WorldLevel == level {
		return proto.StatusCode_StatusCode_Ok
	}
	local := s.localWorldLevel()
	if active := s.GetSceneModel().WorldLevel; active > 0 {
		local.ObservedActive = unionIDs(local.ObservedActive, []uint32{active})
	}
	s.Scene.WorldLevel = level
	s.SetActiveTime()
	return proto.StatusCode_StatusCode_Ok
}

func (s *Player) RecordWorldLevelEvent(condition int32, param uint32, amount uint64) {
	if amount == 0 {
		return
	}
	for _, cfg := range gdconf.GetWorldLevelConfigurations() {
		for _, entry := range cfg.WorldLevelInfo {
			id := uint32(entry.AchieveID)
			rule := gdconf.GetAchieveConfigure(id)
			if rule == nil || rule.CountParam <= 0 || rule.NewAchieveCondition != condition || len(rule.Param) == 0 || !slices.Contains(rule.Param, int32(param)) {
				continue
			}
			local := s.localWorldLevel()
			if local.Achieves == nil {
				local.Achieves = map[uint32]uint64{}
			}
			limit := uint64(rule.CountParam)
			local.Achieves[id] = min(limit, min(local.Achieves[id], limit)+min(amount, limit))
			s.SetActiveTime()
		}
	}
}
