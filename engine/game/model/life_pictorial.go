package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"sort"
)

// Exact observed history takes precedence. Older captures can prove a lower
// bound via their per-recipe achievements; it must never be described as an
// exact reconstruction of the original production count.
func (s *Player) LifePictorialCounts(kind proto.LifeType) []*proto.LifeAchieveCount {
	counts := map[uint32]uint64{}
	if cfg := gdconf.GetLifeConfig(kind); cfg != nil {
		for id, r := range cfg.Recipes {
			if r.IsShow {
				counts[id] = 0
			}
		}
	}
	if kind == 2 {
		if cfg := gdconf.GetFishingConfig(); cfg != nil {
			for id, r := range cfg.Fish {
				if r.IsShow {
					counts[id] = 0
				}
			}
		}
	}
	if s.Progress != nil {
		for _, r := range s.Progress.LifeHistory[uint32(kind)].GetLifeAchieveCountLst() {
			counts[r.Id] = r.Count
		}
	}
	local := s.CraftCounts(kind)
	if kind == 2 {
		local = s.FishingCounts()
	}
	if s.Progress == nil || s.Progress.LifeHistory[uint32(kind)] == nil {
		if s.PictorialMinimums == nil {
			s.PictorialMinimums = map[uint32]map[uint32]uint64{}
		}
		floor, exists := s.PictorialMinimums[uint32(kind)]
		if !exists {
			floor = map[uint32]uint64{}
			localCounts := map[uint32]uint64{}
			for _, row := range local {
				localCounts[row.Id] = row.Count
			}
			life := s.GetLifeInfo(kind).GetLifeAchieve()
			observed := map[uint32]uint64{}
			for _, row := range life.GetLifeAchieve_() {
				observed[row.AchieveId] = row.Count
			}
			for _, id := range life.GetRewardedLifeAchieveIdLst() {
				if cfg := gdconf.GetAchieveConfigure(id); cfg != nil && cfg.CountParam > 0 {
					observed[id] = max(observed[id], uint64(cfg.CountParam))
				}
			}
			add := func(id uint32, rewards []gdconf.LifeReward) {
				var minimum uint64
				for _, reward := range rewards {
					if cfg := gdconf.GetAchieveConfigure(reward.AchieveConditionID); cfg != nil && cfg.CountParam > 0 {
						minimum = max(minimum, min(observed[reward.AchieveConditionID], uint64(cfg.CountParam)))
					}
				}
				// Current achievements may already include local crafts. Freeze
				// only the proven pre-local remainder, then count future crafts once.
				if minimum > localCounts[id] {
					floor[id] = minimum - localCounts[id]
				}
			}
			if cfg := gdconf.GetLifeConfig(kind); cfg != nil {
				for id, row := range cfg.Recipes {
					add(id, row.Rewards())
				}
			}
			if kind == 2 {
				if cfg := gdconf.GetFishingConfig(); cfg != nil {
					for id, row := range cfg.Fish {
						add(id, row.FishAchieveRewards)
					}
				}
			}
			s.PictorialMinimums[uint32(kind)] = floor
			s.SetActiveTime()
		}
		for id, n := range floor {
			counts[id] = n
		}
	}
	for _, r := range local {
		if ^uint64(0)-counts[r.Id] < r.Count {
			counts[r.Id] = ^uint64(0)
		} else {
			counts[r.Id] += r.Count
		}
	}
	ids := []uint32{}
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := []*proto.LifeAchieveCount{}
	for _, id := range ids {
		out = append(out, &proto.LifeAchieveCount{Id: id, Count: counts[id]})
	}
	return out
}
