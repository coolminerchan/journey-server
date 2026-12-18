package saveimport

import (
	"fmt"
	"gucooing/lolo/game/model"
)

// A loaded avatar needs a real active preset. A hidden hat can legitimately
// be zero. Hair and clothing must exist, and every worn item must reference
// the same outfit in the merged wardrobe. Never grant cosmetic items here.
func checkWornOutfit(p *model.Player, c *model.CharacterInfo, missing map[string]bool) {
	if c == nil || p == nil || p.Item == nil {
		return
	}
	worn := c.OutfitPresetList[c.InUseOutfitPresetIndex]
	if worn == nil || worn.Hair == 0 || worn.Clothes == 0 || worn.PresetIndex != c.InUseOutfitPresetIndex {
		missing[fmt.Sprintf("角色 %d 的当前发型或服装预设，请补齐完整穿戴档案", c.CharacterId)] = true
		return
	}
	for _, id := range []uint32{worn.Hat, worn.Hair, worn.Clothes} {
		if id == 0 {
			continue
		}
		if item := p.Item.ItemFashionMap[id]; item == nil || item.OutfitId != id {
			missing[fmt.Sprintf("角色 %d 正在使用的装扮 %d，请补齐衣柜档案", c.CharacterId, id)] = true
		}
	}
}
