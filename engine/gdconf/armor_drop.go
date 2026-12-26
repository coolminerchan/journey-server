package gdconf

import "gucooing/lolo/protocol/excel"

func GetArmorDropProperty(id uint32, level uint32) *excel.ArmorPropertyGroupInfo {
	conf := GetArmorAllInfo(id)
	if conf == nil {
		return nil
	}
	for _, property := range cc.Excel.Armor.all.GetArmorProperty().GetDatas() {
		if property.ID != conf.ArmorInfo.ArmorPropertyID {
			continue
		}
		for _, group := range property.ArmorPropertyGroupInfo {
			if uint32(group.MinLevel) <= level && level <= uint32(group.MaxLevel) {
				return group
			}
		}
	}
	return nil
}

// RandomArmorRewardAllowed restricts random loot only. In the shipped CN
// client, suit slots 8..10 have placeholder names and three empty icon paths.
// Equipment 4 and 5 have no set bonus but are valid.
func RandomArmorRewardAllowed(id uint32) bool {
	row := GetArmorAllInfo(id)
	item := GetItemConfigure(id)
	if row == nil || row.ArmorInfo == nil || item == nil || item.NewBagItemTag != 3 ||
		uint32(row.ArmorInfo.ItemID) != id || uint32(item.TextID) != id || uint32(item.IconID) != id {
		return false
	}
	a := row.ArmorInfo
	if a.NewWeaponSystemType < 1 || a.NewWeaponSystemType > 4 ||
		a.NewEquipType < 0 || a.NewEquipType > 2 || item.Quality < 0 || item.Quality > 4 ||
		a.SuitIndex < 1 || a.SuitIndex > 7 {
		return false
	}
	// Fail closed for unreviewed IDs. All 420 named templates use this layout.
	return id == uint32(2000000+a.NewWeaponSystemType*100000+(a.NewEquipType+1)*10000+(item.Quality+1)*1000+a.SuitIndex)
}
