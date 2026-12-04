package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
)

// Repair the old unique-item bug from already claimed, unconditional fixed
// rewards only. Inventory is raised to a proven minimum; never reduced, and
// currencies or random/conditional pools are never replayed.
func (s *Player) ReconcileLifeStatRewards() ([]*proto.ItemDetail, proto.StatusCode) {
	expected := map[uint32]int64{}
	for kind := proto.LifeType(1); kind <= 6; kind++ {
		cfg := gdconf.GetLifeConfig(kind)
		if cfg == nil {
			continue
		}
		seen := map[uint32]bool{}
		for _, id := range s.GetLifeInfo(kind).GetLifeAchieve().GetRewardedLifeAchieveIdLst() {
			if seen[id] {
				continue
			}
			seen[id] = true
			reward, ok := cfg.Rewards[id]
			if !ok {
				continue
			}
			pool := gdconf.GetRewardPool(reward.RewardID)
			if pool == nil {
				continue
			}
			for _, group := range pool.RewardPoolGroup {
				sub := gdconf.GetRewardItemPool(uint32(group.RewardPoolGroupID))
				if sub == nil {
					continue
				}
				for _, row := range sub.RewardItemPoolGroup {
					if row.ItemID <= 0 || row.ItemMinCount <= 0 || row.ItemMinCount != row.ItemMaxCount || len(row.NeedItems) > 0 || row.MinLevelLimit > 1 || row.MaxLevelLimit < 50 {
						continue
					}
					item := gdconf.GetItemConfigure(uint32(row.ItemID))
					if item == nil || item.NewBagItemTag != 23 || gdconf.GetPlayerAbilityConfigure(row.ItemID) == nil {
						continue
					}
					n := int64(row.ItemMinCount)
					if expected[uint32(row.ItemID)] > math.MaxInt32-n {
						return nil, proto.StatusCode_StatusCode_SysErr
					}
					expected[uint32(row.ItemID)] += n
				}
			}
		}
	}
	rewards := []LifeBalance{}
	stock := s.GetItemModel().GetItemBaseMap()
	for id, n := range expected {
		old := int64(0)
		if v := stock[id]; v != nil {
			if v.ItemType != 23 || v.Num < 0 {
				return nil, proto.StatusCode_StatusCode_SysErr
			}
			old = v.Num
		}
		if old < n {
			rewards = append(rewards, LifeBalance{ID: id, Count: n - old, Tag: 23})
		}
	}
	if len(rewards) == 0 {
		return nil, 1
	}
	_, changed, status := s.LifeTransaction(nil, rewards, func() {})
	return changed, status
}
