package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"maps"
	"math"
	"slices"
	"time"
)

type FishingCatch struct {
	ID     uint32            `json:"id"`
	Length float32           `json:"length"`
	Size   int32             `json:"size"`
	Tag    proto.EBagItemTag `json:"tag"`
}
type FishingCast struct {
	Rod       uint32           `json:"rod,omitempty"`
	HeldCosts map[uint32]int64 `json:"heldCosts,omitempty"`

	Ends     int64             `json:"ends"`
	Day      bool              `json:"day"`
	Fish     []FishingCatch    `json:"fish"`
	Response *proto.FishingRsp `json:"response"`
}
type FishingRecord struct {
	Count     uint64  `json:"count"`
	MaxLength float32 `json:"max_length"`
}
type FishingState struct {
	Pending *FishingCast              `json:"pending,omitempty"`
	Casts   uint64                    `json:"casts"`
	Fish    map[uint32]*FishingRecord `json:"fish,omitempty"`
}

func (s *Player) BeginFishing(cast *FishingCast, costs map[uint32]int64) ([]*proto.ItemDetail, proto.StatusCode) {
	if s.Fishing != nil && s.Fishing.Pending != nil {
		return nil, proto.StatusCode_StatusCode_IsFishing
	}
	if cast == nil || cast.Ends <= 0 || cast.Response == nil || len(cast.Fish) > 10 {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	for _, fish := range cast.Fish {
		if fish.ID == 0 || math.IsNaN(float64(fish.Length)) || math.IsInf(float64(fish.Length), 0) || fish.Length < 0 || !gameplayStackTag(fish.Tag) {
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
	}
	if cast.Rod != 0 && gdconf.GetGameplayRules().Fishing.CancelKeepsBait {
		balances := s.GetItemModel().GetItemBaseMap()
		for id, n := range costs {
			if n <= 0 || balances[id] == nil || balances[id].Num < n {
				return nil, proto.StatusCode_StatusCode_ItemNotEnough
			}
		}
		cast.HeldCosts = map[uint32]int64{}
		items := []*proto.ItemDetail{}
		for _, id := range slices.Sorted(maps.Keys(costs)) {
			n := costs[id]
			cast.HeldCosts[id] = n
			balances[id].Num -= n
			items = append(items, balances[id].ItemDetail())
		}
		if s.Fishing == nil {
			s.Fishing = &FishingState{}
		}
		s.Fishing.Pending = cast
		return items, 1
	}
	_, items, status := s.LifeTransaction(costs, nil, func() {
		if s.Fishing == nil {
			s.Fishing = &FishingState{}
		}
		s.Fishing.Pending = cast
	})
	return items, status
}
func (s *Player) CancelFishing() ([]*proto.ItemDetail, proto.StatusCode) {
	if s.Fishing == nil || s.Fishing.Pending == nil {
		return nil, 1
	}
	costs := s.Fishing.Pending.HeldCosts
	balances := s.GetItemModel().GetItemBaseMap()
	for id, n := range costs {
		if n <= 0 || balances[id] == nil || balances[id].Num > math.MaxInt64-n {
			return nil, proto.StatusCode_StatusCode_SysErr
		}
	}
	var items []*proto.ItemDetail
	for _, id := range slices.Sorted(maps.Keys(costs)) {
		balances[id].Num += costs[id]
		items = append(items, balances[id].ItemDetail())
	}
	s.Fishing.Pending = nil
	return items, 1
}
func (s *Player) FinishFishing(now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode, bool) {
	if s.Fishing == nil || s.Fishing.Pending == nil || now.UnixMilli() < s.Fishing.Pending.Ends {
		return nil, nil, 0, false
	}
	cast := s.Fishing.Pending
	rewards := []LifeBalance{}
	counts := map[uint32]int64{}
	for _, fish := range cast.Fish {
		counts[fish.ID]++
	}
	for id, count := range counts {
		tag := proto.EBagItemTag(0)
		for _, fish := range cast.Fish {
			if fish.ID == id {
				tag = fish.Tag
				break
			}
		}
		rewards = append(rewards, LifeBalance{ID: id, Count: count, Tag: tag})
	}
	if s.Fishing.Casts == math.MaxUint64 {
		return nil, nil, proto.StatusCode_StatusCode_SysErr, true
	}
	for id, count := range counts {
		if old := s.Fishing.Fish[id]; old != nil && old.Count > math.MaxUint64-uint64(count) {
			return nil, nil, proto.StatusCode_StatusCode_SysErr, true
		}
	}
	var rod *ItemWeaponInfo
	if cast.Rod != 0 {
		rod = s.GetItemModel().GetItemWeaponInfo(cast.Rod)
		if rod == nil || rod.Durability < cast.Response.GetFishingEventResult().GetCostEndurance() {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough, true
		}
	}
	granted, changed, status := s.LifeTransaction(nil, rewards, func() {
		s.Fishing.Casts++
		if s.Fishing.Fish == nil {
			s.Fishing.Fish = map[uint32]*FishingRecord{}
		}
		for _, fish := range cast.Fish {
			r := s.Fishing.Fish[fish.ID]
			if r == nil {
				r = &FishingRecord{}
				s.Fishing.Fish[fish.ID] = r
			}
			r.Count++
			r.MaxLength = max(r.MaxLength, fish.Length)
		}
		s.Fishing.Pending = nil
	})
	if status == 1 {
		if rod != nil {
			rod.Durability -= cast.Response.GetFishingEventResult().GetCostEndurance()
			changed = append(changed, rod.ItemDetail())
		}
		if len(cast.HeldCosts) > 0 {
			s.RecordActivityCosts(cast.HeldCosts)
		}
		s.recordFishingProgress(cast)
		s.RecordActivityEvent(26, 0, uint64(len(cast.Fish)))
		s.SetActiveTime()
	}
	return granted, changed, status, true
}
func (s *Player) recordFishingProgress(cast *FishingCast) {
	cfg := gdconf.GetLifeConfig(2)
	fishConfig := gdconf.GetFishingConfig()
	if cfg == nil || fishConfig == nil {
		return
	}
	life := s.GetLifeInfo(2)
	increments := map[uint32]uint64{}
	for _, fish := range cast.Fish {
		if definition := fishConfig.Fish[fish.ID]; definition != nil {
			for _, reward := range definition.FishAchieveRewards {
				increments[reward.AchieveConditionID]++
			}
		}
	}
	for id, amount := range increments {
		record := lifeRecord(life, id)
		record.Count = min(math.MaxUint64-amount, record.Count) + amount
	}
	if level := cfg.Levels[life.LifeBaseInfo.Level]; level != nil {
		for _, rule := range level.Rules() {
			ach := gdconf.GetAchieveConfigure(rule.AchieveConditionID)
			if ach == nil {
				continue
			}
			var n uint64
			switch ach.NewAchieveCondition {
			case 26:
				if len(cast.Fish) > 0 && len(ach.Param) == 0 {
					n = 1
				}
			case 27:
				if len(cast.Fish) == 0 && len(ach.Param) == 0 {
					n = 1
				}
			case 28:
				if len(ach.Param) == 1 {
					for _, fish := range cast.Fish {
						if fish.ID == uint32(ach.Param[0]) {
							n++
						}
					}
				}
			case 30:
				if len(ach.Param) == 1 && (ach.Param[0] == 1 && cast.Day || ach.Param[0] == 2 && !cast.Day) {
					n = 1
				}
			case 31:
				for _, fish := range cast.Fish {
					if len(ach.Param) == 1 && fish.Size == ach.Param[0] || len(ach.Param) == 0 && fish.Size == 3 {
						n++
					}
				}
			}
			if n == 0 {
				continue
			}
			record := lifeRecord(life, rule.AchieveConditionID)
			before := min(record.Count, rule.CompleteLimit)
			record.Count = min(record.Count, math.MaxUint64-n) + n
			after := min(record.Count, rule.CompleteLimit)
			if after > before && life.LifeBaseInfo.ProficiencyValue < level.UpgradeLevelByProficiency {
				remaining := uint64(level.UpgradeLevelByProficiency - life.LifeBaseInfo.ProficiencyValue)
				life.LifeBaseInfo.ProficiencyValue += uint32(min((after-before)*uint64(rule.Proficiency), remaining))
			}
		}
	}
	s.SaveLifeInfo(life)
}
func (s *Player) FishingCounts() []*proto.LifeAchieveCount {
	out := []*proto.LifeAchieveCount{}
	if s.Fishing != nil {
		for id, record := range s.Fishing.Fish {
			out = append(out, &proto.LifeAchieveCount{Id: id, Count: record.Count})
		}
	}
	return out
}
func CloneFishingResponse(cast *FishingCast) *proto.FishingRsp {
	return pb.Clone(cast.Response).(*proto.FishingRsp)
}
