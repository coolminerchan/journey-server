package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/upgradematerials"
)

func (s *Player) SupplyStarterMaterials() {
	inventory := s.GetItemModel()
	for _, mat := range upgradematerials.All {
		item := gdconf.GetItemConfigure(mat.ID)
		if item == nil || item.NewBagItemTag != mat.Tag {
			continue
		}
		var count int64
		if row := inventory.GetItemBaseInfo(mat.ID); row != nil {
			count = row.Num
		}
		if count >= 0 && count < upgradematerials.StarterQuantity {
			inventory.AddItemBase(mat.ID, upgradematerials.StarterQuantity-count)
		}
	}
}
