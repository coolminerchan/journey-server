package gdconf

import "gucooing/lolo/protocol/excel"

func (g *GameConfig) loadIntimacyLevels() {
	var rows excel.AllIntimacyDatas
	ReadJson(g.excelPath, "Intimacy.json", &rows)
	g.intimacyStages = rows.GetIntimacyStage().GetDatas()
}
func IntimacyLevel(points uint32) uint32 {
	var level uint32
	for _, row := range cc.intimacyStages {
		if row.IntimacyLevel > 0 && row.IntimacyConditionValue >= 0 && uint32(row.IntimacyConditionValue) <= points {
			level = max(level, uint32(row.IntimacyLevel))
		}
	}
	return level
}
