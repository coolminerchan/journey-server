package gdconf

// The distributed area unlock rows have no FlagID values. Join scenic
// RelationID to AreaRelationData.ScenicID within its own scene. A dungeon
// has no area column, so defer it to the first real area activation in that
// scene. Neither route grants completion, a key, or entry permission.
func (g *GameConfig) indexExploration(c *MapEventCatalog, scenicAreas map[uint32]map[uint32]uint32) error {
	scenery, err := readActivityRows[struct{ ID uint32 }](g.excelPath, "Scenic", "Scenic")
	if err != nil {
		return err
	}
	known := map[uint32]bool{}
	for _, row := range scenery {
		known[row.ID] = true
	}
	c.ExplorationFlags = map[uint32][]uint32{}
	c.QuestMapFlags = map[uint32]bool{}
	for _, resource := range g.Excel.Quest.Resources {
		for _, item := range resource.QuestResourceItems {
			id := uint32(item.QuestResourceID)
			row := g.Excel.Flag.FlagMap[id]
			if item.NewQuestResourceType == 1 && row != nil && item.SceneID == row.SceneID {
				c.QuestMapFlags[id] = true
			}
		}
	}
	for scene, rows := range g.Excel.Flag.SceneFlagMap {
		cfg := g.Config.SceneConfig.SceneMap[scene]
		if cfg == nil || len(c.Areas[scene]) == 0 {
			continue
		}
		dungeons := map[uint32]bool{}
		for _, row := range cfg.Info.DungeonInfos {
			dungeons[uint32(row.ID)] = true
		}
		for _, row := range rows {
			id := uint32(row.ID)
			if c.QuestMapFlags[id] {
				continue
			}
			for _, part := range row.FlagGroupInfo {
				if !part.IsItemUnlock || part.RelationID <= 0 {
					continue
				}
				target := uint32(part.RelationID)
				switch part.NewMissionType {
				case 1:
					if !known[target] {
						continue
					}
					if area := scenicAreas[scene][target]; area != 0 {
						c.AreaFlags[area] = append(c.AreaFlags[area], id)
						break
					}
					// Four scenery rows have no AreaRelationData mapping.
					c.ExplorationFlags[scene] = append(c.ExplorationFlags[scene], id)
				case 5, 7:
					d := g.Excel.Dungeon.DungeonMap[target]
					room := g.Config.SceneConfig.DungeonSceneMap[target]
					if d == nil || d.ID != part.RelationID || d.NewMissionType != part.NewMissionType || d.CheckQuestID != 0 || room == nil || len(room.Info.GetBorn()) == 0 {
						continue
					}
					// The academy's third entrance is absent from DungeonInfos
					// but has both an explicit WorldID and matching scene flag.
					if !dungeons[target] && uint32(d.WorldID) != scene {
						continue
					}
					c.ExplorationFlags[scene] = append(c.ExplorationFlags[scene], id)
				default:
					continue
				}
				break // one marker per flag, not one per difficulty
			}
		}
	}
	return nil
}
