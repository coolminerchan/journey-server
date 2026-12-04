package gdconf

import "gucooing/lolo/protocol/excel"

type Handicraft struct {
	Recipes map[uint32]*excel.HandicraftItemConfigure
	Skills  map[uint32]map[uint32]*excel.HandicraftSpellItemsConfigureItem
}

func (g *GameConfig) loadHandicraft() {
	info := &Handicraft{Recipes: map[uint32]*excel.HandicraftItemConfigure{}, Skills: map[uint32]map[uint32]*excel.HandicraftSpellItemsConfigureItem{}}
	g.Excel.Handicraft = info
	all := new(excel.AllHandicraftDatas)
	ReadJson(g.excelPath, "Handicraft.json", &all)
	for _, row := range all.GetHandicraftItem().GetDatas() {
		if row.ID > 0 {
			info.Recipes[uint32(row.ID)] = row
		}
	}
	for _, row := range all.GetHandicraftSpell().GetDatas() {
		levels := map[uint32]*excel.HandicraftSpellItemsConfigureItem{}
		for _, level := range row.HandicraftSpellItems {
			if level.Level > 0 {
				levels[uint32(level.Level)] = level
			}
		}
		info.Skills[uint32(row.ID)] = levels
	}
}

func GetHandicraftRecipe(id uint32) *excel.HandicraftItemConfigure {
	if cc == nil || cc.Excel == nil || cc.Excel.Handicraft == nil {
		return nil
	}
	return cc.Excel.Handicraft.Recipes[id]
}
func GetHandicraftSkill(id, level uint32) *excel.HandicraftSpellItemsConfigureItem {
	if cc == nil || cc.Excel == nil || cc.Excel.Handicraft == nil {
		return nil
	}
	return cc.Excel.Handicraft.Skills[id][level]
}
