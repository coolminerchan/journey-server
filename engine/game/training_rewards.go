package game

import (
	"fmt"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
)

func trainingRewardSpecs(cfg *excel.DungeonConfigure) ([]gdconf.GameplayReward, error) {
	if override, ok := gdconf.GetGameplayRules().Dungeons[uint32(cfg.ID)]; ok {
		return override.Rewards, nil
	}
	// Retain explicit preview amounts. Unknown quantities/pool weights cannot
	// establish official rates; use a local one-item draw from the displayed
	// candidates instead of silently substituting unrelated gold and books.
	preview := gdconf.GetManualShowRewardConfigure(uint32(cfg.ShowRewardID))
	if preview != nil && len(preview.ManualRewardItems) > 0 {
		fixed := []gdconf.GameplayReward{}
		unknown := []uint32{}
		unknownBeforeFilter := 0
		for _, item := range preview.ManualRewardItems {
			if item.ItemID <= 0 || len(item.NeedItems) > 0 || item.ShowItemID != 0 || gdconf.GetItemConfigure(uint32(item.ItemID)) == nil {
				if item.ShowNum > 0 {
					return nil, fmt.Errorf("training dungeon %d has unsupported fixed preview item %d; reward was not substituted", cfg.ID, item.ItemID)
				}
				continue
			}
			if item.ShowNum <= 0 {
				unknownBeforeFilter++
				if gdconf.GetItemConfigure(uint32(item.ItemID)).NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Weapon) {
					if allowed, _ := gdconf.WeaponRewardAllowed(uint32(item.ItemID)); !allowed {
						continue
					}
				}
				unknown = append(unknown, uint32(item.ItemID))
				continue
			}
			fixed = append(fixed, gdconf.GameplayReward{ItemID: uint32(item.ItemID), Min: int64(item.ShowNum), Max: int64(item.ShowNum)})
		}
		if unknownBeforeFilter > 0 && len(unknown) == 0 {
			return nil, fmt.Errorf("training dungeon %d has no verified reward candidates; original preview pool size %d", cfg.ID, unknownBeforeFilter)
		}
		if len(unknown) > 0 {
			id := unknown[rand.IntN(len(unknown))]
			fixed = append(fixed, gdconf.GameplayReward{ItemID: id, Min: 1, Max: 1})
		}
		if len(fixed) > 0 {
			return fixed, nil
		}
	}
	return gdconf.GetGameplayRules().RepeatRewards, nil
}
