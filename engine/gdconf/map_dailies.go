package gdconf

// Physical Side templates used by the owner's repeating map schedule. NewType2
// is still Side, not an assertion that the client classifies these as Daily4.
type MapDailyDefinition struct {
	QuestID, ConditionID, SceneID, FlagID, RelationID uint32
	MissionType                                       int32
}

func (g *GameConfig) loadMapDailyDefinitions() {
	g.MapDailies = map[uint32]MapDailyDefinition{}
	for id, quest := range g.Excel.Quest.QuestInfos {
		cfg, group := quest.Config, quest.ConditionSetGroup
		if cfg.NewType != 2 || cfg.LimitNum != 1 || group == nil || len(group.QuestConditionSet) != 1 {
			continue
		}
		set := group.QuestConditionSet[0]
		if len(set.AchieveConditionID) != 1 || len(set.ResourceID) != 1 {
			continue
		}
		condition := g.Excel.Achieve.AchieveMap[uint32(set.AchieveConditionID[0])]
		resource := g.Excel.Quest.Resources[uint32(set.ResourceID[0])]
		if condition == nil || condition.NewAchieveCondition != 4 || condition.CountParam != 1 || len(condition.Param) != 1 || resource == nil {
			continue
		}
		for _, item := range resource.QuestResourceItems {
			flag := g.Excel.Flag.FlagMap[uint32(item.QuestResourceID)]
			if item.NewQuestResourceType != 1 || !item.IsShow_QuestStatus1 || flag == nil || flag.SceneID != item.SceneID || item.SceneID <= 0 {
				continue
			}
			for _, part := range flag.FlagGroupInfo {
				if part.IsItemUnlock && part.RelationID == condition.Param[0] && (part.NewMissionType == 0 || part.NewMissionType == 2 || part.NewMissionType == 3 || part.NewMissionType == 4 || part.NewMissionType == 6) {
					g.MapDailies[id] = MapDailyDefinition{QuestID: id, ConditionID: uint32(condition.ID), SceneID: uint32(item.SceneID), FlagID: uint32(flag.ID), RelationID: uint32(part.RelationID), MissionType: part.NewMissionType}
				}
			}
		}
	}
}

func GetMapDailyDefinitions() map[uint32]MapDailyDefinition {
	if cc == nil {
		return nil
	}
	return cc.MapDailies
}
