package model

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gucooing/lolo/gdconf"
)

type WardrobeGrantPlan struct {
	Missing    []uint32 `json:"wardrobe_ids,omitempty"`
	Owned      int      `json:"wardrobe_owned"`
	Restricted int      `json:"wardrobe_restricted"`
	Eligible   int      `json:"wardrobe_eligible"`
}

func (p *Player) PlanWardrobeGrant(c *gdconf.WardrobeCatalog) (WardrobeGrantPlan, error) {
	var plan WardrobeGrantPlan
	if c == nil {
		return plan, fmt.Errorf("未载入当前版本的服饰目录")
	}
	for _, entry := range c.Entries {
		if !entry.AssetPresent || entry.Sold || entry.Disabled {
			continue
		}
		if entry.OnlyCharacter != 0 && (p.Character == nil || p.Character.CharacterMap[entry.OnlyCharacter] == nil) {
			plan.Restricted++
			continue
		}
		plan.Eligible++
		if p.Item != nil {
			if row, exists := p.Item.ItemFashionMap[entry.ID]; exists {
				if row == nil || row.ItemBaseInfo == nil || row.OutfitId != entry.ID || row.ItemId != entry.ID {
					return plan, fmt.Errorf("服饰 %d 的库存记录异常", entry.ID)
				}
				plan.Owned++
				continue
			}
		}
		plan.Missing = append(plan.Missing, entry.ID)
	}
	return plan, nil
}
func (p WardrobeGrantPlan) Digest(user uint32) string {
	b, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(fmt.Sprintf("%d/", user)), b...)))
}
