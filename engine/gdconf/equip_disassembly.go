package gdconf

import "math"

type DisassemblyReward struct {
	Item     uint32
	Min, Max int64
	Chance   float64
}

// The client reads DisassembleID from the actual level property row, not ItemID
// or quality arithmetic (UIDisassembleSystem.OnCalculationExp).
func EquipmentDisassembly(weapon bool, template, level uint32) ([]DisassemblyReward, bool) {
	if cc == nil || cc.Excel == nil || level == 0 {
		return nil, false
	}
	var id int32
	if weapon {
		def := GetWeaponAllInfo(template)
		if def == nil || def.WeaponInfo == nil {
			return nil, false
		}
		for _, row := range def.PropertyGroup {
			if row != nil && row.MinLevel > 0 && int64(level) >= int64(row.MinLevel) && int64(level) <= int64(row.MaxLevel) {
				if id != 0 && id != row.DisassembleID {
					return nil, false
				}
				id = row.DisassembleID
			}
		}
	} else {
		row := GetArmorDropProperty(template, level)
		if row == nil || row.MinLevel < 1 || int64(level) < int64(row.MinLevel) || int64(level) > int64(row.MaxLevel) {
			return nil, false
		}
		id = row.DisassembleID
	}
	if id <= 0 {
		return nil, false
	}
	out := []DisassemblyReward{}
	if weapon {
		for _, def := range cc.Excel.Weapon.all.GetWeaponDisassemble().GetDatas() {
			if def.ID != id {
				continue
			}
			for _, row := range def.WeaponDisassembleItem {
				out = append(out, DisassemblyReward{uint32(row.ItemID), int64(row.ItemMinCount), int64(row.ItemMaxCount), float64(row.ItemRate)})
			}
		}
	} else {
		for _, def := range cc.Excel.Armor.all.GetArmorDisassemble().GetDatas() {
			if def.ID != id {
				continue
			}
			for _, row := range def.ArmorDisassembleItem {
				out = append(out, DisassemblyReward{uint32(row.ItemID), int64(row.ItemMinCount), int64(row.ItemMaxCount), float64(row.ItemRate)})
			}
		}
	}
	if len(out) == 0 || len(out) > 100 {
		return nil, false
	}
	for _, row := range out {
		if row.Item == 0 || GetItemConfigure(row.Item) == nil || row.Min < 1 || row.Max < row.Min || row.Max > 1000000 || math.IsNaN(row.Chance) || math.IsInf(row.Chance, 0) || row.Chance < 0 || row.Chance > 1 {
			return nil, false
		}
	}
	return out, true
}
