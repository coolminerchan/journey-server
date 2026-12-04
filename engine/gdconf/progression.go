package gdconf

import (
	"encoding/json"
	"gucooing/lolo/protocol/excel"
	"time"
)

type CollectionLevel struct {
	Level      uint32
	NeedExp    uint32
	GuideVoice uint32
}

type ProgressionCatalog struct {
	CollectionLevels map[int32]map[uint32]map[uint32]CollectionLevel
	Groups           map[uint32]*excel.AchieveQuestConfigure
	Tasks            map[uint32][]*excel.AchieveQuestGroupInfo
	TaskGroups       map[uint32]uint32
	Abyss            *excel.AllAbyssDatas
}

func (g *GameConfig) loadProgression() {
	var all excel.AllAchieveQuestDatas
	ReadJson(g.excelPath, "AchieveQuest.json", &all)
	p := &ProgressionCatalog{Groups: map[uint32]*excel.AchieveQuestConfigure{}, Tasks: map[uint32][]*excel.AchieveQuestGroupInfo{}, TaskGroups: map[uint32]uint32{}, Abyss: new(excel.AllAbyssDatas)}
	byID := map[int32][]*excel.AchieveQuestGroupInfo{}
	for _, row := range all.GetAchieveQuestGroup().GetDatas() {
		byID[row.ID] = row.AchieveQuestGroupInfo
	}
	for _, row := range all.GetAchieveQuest().GetDatas() {
		id := uint32(row.AchieveGroupID)
		p.Groups[id] = row
		p.Tasks[id] = byID[row.AchieveGroupID]
		for _, task := range p.Tasks[id] {
			p.TaskGroups[uint32(task.AchieveConditionID)] = id
		}
	}
	ReadJson(g.excelPath, "Abyss.json", p.Abyss)
	p.CollectionLevels = map[int32]map[uint32]map[uint32]CollectionLevel{}
	var raw map[string]struct{ Datas []map[string]json.RawMessage }
	ReadJson(g.excelPath, "Level.json", &raw)
	for kind, name := range map[int32]string{1: "FileLevel", 2: "CollectItemLevel", 3: "BookLevel", 4: "TapeLevel", 5: "PortalLevel", 6: "DataLevel", 7: "PhotoLevel", 8: "CrystalLevel", 9: "PhotoItemLevel"} {
		p.CollectionLevels[kind] = map[uint32]map[uint32]CollectionLevel{}
		for _, row := range raw[name].Datas {
			var scene uint32
			json.Unmarshal(row["ID"], &scene)
			var levels []CollectionLevel
			json.Unmarshal(row[name+"Info"], &levels)
			p.CollectionLevels[kind][scene] = map[uint32]CollectionLevel{}
			for _, lv := range levels {
				p.CollectionLevels[kind][scene][lv.Level] = lv
			}
		}
	}
	g.Progression = p
}

func GetProgressionCatalog() *ProgressionCatalog {
	if cc == nil {
		return nil
	}
	return cc.Progression
}

func CurrentAbyssSeason(now time.Time) uint32 {
	c := GetProgressionCatalog()
	if c == nil {
		return 0
	}
	return AbyssSeasonAt(c.Abyss, now)
}

// The offline supplement validates the same actual season without loading or
// starting a game instance. It reads the selected instance's resource tables.
func AbyssSeasonAt(all *excel.AllAbyssDatas, now time.Time) uint32 {
	var id uint32
	loc := time.FixedZone("Game", 8*3600)
	for _, row := range all.GetAbyssSeason().GetDatas() {
		if row.StartTime == "" || row.EndTime == "" {
			continue
		}
		a, e := time.ParseInLocation("2006-01-02 15:04:05", row.StartTime, loc)
		b, e2 := time.ParseInLocation("2006-01-02 15:04:05", row.EndTime, loc)
		if e == nil && e2 == nil && !now.Before(a) && !now.After(b) {
			id = max(id, uint32(row.ID))
		}
	}
	return id
}
func AbyssSeasonForDungeon(dungeon uint32, now time.Time) uint32 {
	c := GetProgressionCatalog()
	if c == nil {
		return 0
	}
	active := CurrentAbyssSeason(now)
	for _, season := range c.Abyss.GetAbyssSeason().GetDatas() {
		if uint32(season.ID) != active && season.StartTime != "" {
			continue
		}
		for _, stage := range c.Abyss.GetAbyssStage().GetDatas() {
			if stage.ID != season.SeasonStage {
				continue
			}
			for _, row := range stage.AbyssStageGroupInfo {
				if uint32(row.DungeonID) == dungeon {
					return uint32(season.ID)
				}
			}
		}
	}
	return 0
}
