package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"sort"
)

// Reconstruct old saves from their preserved unlock/stat items too. Each
// earlier tier remains in inventory in the captured official account.
func (s *Player) PlayerAbilities() []*proto.PlayerAbility {
	levels := map[uint32]uint32{}
	for id, level := range s.Abilities {
		levels[id] = level
	}
	stock := s.GetItemModel().GetItemBaseMap()
	for id, cfg := range gdconf.GetAbilityMap() {
		if v := stock[uint32(cfg.NeedItemID)]; v != nil && v.Num > 0 {
			if _, ok := levels[id]; !ok {
				levels[id] = 0
			}
		}
		for _, row := range cfg.LevelInfo {
			if v := stock[uint32(row.RewardItemID)]; v != nil && v.Num > 0 {
				levels[id] = max(levels[id], uint32(row.Level))
			}
		}
	}
	ids := []uint32{}
	for id := range levels {
		if gdconf.GetAbilityConfigure(id) != nil {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := []*proto.PlayerAbility{}
	for _, id := range ids {
		out = append(out, &proto.PlayerAbility{AbilityId: id, Level: levels[id]})
	}
	return out
}

func (s *Player) UpgradeAbility(id uint32) (*proto.PlayerAbility, []*proto.ItemDetail, proto.StatusCode) {
	cfg := gdconf.GetAbilityConfigure(id)
	if cfg == nil {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	var current *proto.PlayerAbility
	for _, v := range s.PlayerAbilities() {
		if v.AbilityId == id {
			current = v
			break
		}
	}
	if current == nil {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	for _, row := range cfg.LevelInfo {
		if uint32(row.Level) != current.Level+1 {
			continue
		}
		if row.CostItemID <= 0 || row.CostCount <= 0 || row.RewardItemID <= 0 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		item := gdconf.GetItemConfigure(uint32(row.RewardItemID))
		if item == nil || item.NewBagItemTag != 23 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		_, changed, status := s.LifeTransaction(map[uint32]int64{uint32(row.CostItemID): int64(row.CostCount)}, []LifeBalance{{ID: uint32(row.RewardItemID), Count: 1, Tag: 23, Unique: true}}, func() {
			if s.Abilities == nil {
				s.Abilities = map[uint32]uint32{}
			}
			s.Abilities[id] = uint32(row.Level)
		})
		if status != 1 {
			return nil, nil, status
		}
		return &proto.PlayerAbility{AbilityId: id, Level: uint32(row.Level)}, changed, 1
	}
	return nil, nil, proto.StatusCode_StatusCode_BadReq
}
