package model

import "gucooing/lolo/protocol/proto"

// The first inventory notification must already contain the clothing referenced
// by the recruited character. A later login otherwise repairs the view because
// the full inventory is sent again. Publish only objects created by this pull.
// Never grant new items here or add separate rewards to GachaRsp.
func publishRecruitmentGear(notice *proto.PackNotice, before, after *Player, changes []*AddItemCtx) {
	if before == nil || after == nil || after.Item == nil || notice == nil {
		return
	}
	seen := make(map[uint32]bool)
	for _, change := range changes {
		if change == nil {
			continue
		}
		if f, ok := change.EBagItemTag.(*ItemFashionInfo); ok && f != nil {
			seen[f.OutfitId] = true
		}
	}
	for _, change := range changes {
		if change == nil {
			continue
		}
		char, ok := change.EBagItemTag.(*CharacterInfo)
		if !ok || char == nil || (before.Character != nil && before.Character.CharacterMap[char.CharacterId] != nil) {
			continue
		}
		outfit := char.OutfitPresetList[char.InUseOutfitPresetIndex]
		if outfit == nil {
			continue
		}
		for _, id := range []uint32{outfit.Hat, outfit.Hair, outfit.Clothes} {
			if id == 0 || seen[id] || (before.Item != nil && before.Item.ItemFashionMap[id] != nil) {
				continue
			}
			if stock := after.Item.ItemFashionMap[id]; stock != nil {
				notice.Items = append(notice.Items, stock.ItemDetail())
				seen[id] = true
			}
		}
	}
}
