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
