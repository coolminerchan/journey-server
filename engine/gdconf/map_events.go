package gdconf

import "fmt"

// These links come from explicit Scene/Area/Quest configuration references.
// Numeric prefixes are never interpreted as scene ownership.
type MapEventCatalog struct {
	ExplorationFlags map[uint32][]uint32
	QuestMapFlags    map[uint32]bool
	Devices          map[uint32]*RegionDevice
	Areas            map[uint32]map[uint32]bool
	AreaUnlock       map[uint32]uint32
	AreaFlags        map[uint32][]uint32
	CategoryLimits   map[uint32]map[int32]uint32
	CategoryIDs      map[uint32]map[int32]map[uint32]bool
	Encounters       map[uint32]map[uint32]bool
	EncounterIDs     map[uint32]bool
	GeometryPoints   map[uint32]map[uint32]bool
	RiddleScenes     map[uint32]map[uint32]bool
}
type mapAreaLink struct {
	ID            uint32
	AreaDataGroup []struct{ AreaID, UnlockPoolID, RelevancePoolID, AreaLevelID uint32 }
}
type mapRelation struct{ Index, ScenicID, BattleNormalID, BattleGuideID, BattleWeaponID, BattleGatherID, CollectFileID, CollectItemID, CollectBookID, CollectTapeID, CollectPortalID, CollectDataID, ChallengeID, RiddleID uint32 }
type mapUnlock struct {
	ID, Unlock          uint32
	AreaUnlockDataGroup []struct{ FlagID, BattleEncounterID uint32 }
}

func (g *GameConfig) loadMapEvents() error {
	scenes, e := readActivityRows[struct{ ID, AreaID, ProgressID uint32 }](g.excelPath, "Scene", "Scene")
	if e != nil {
		return e
	}
	areas, e := readActivityRows[mapAreaLink](g.excelPath, "Area", "AreaData")
	if e != nil {
		return e
	}
	unlocks, e := readActivityRows[mapUnlock](g.excelPath, "Area", "AreaUnlockData")
	if e != nil {
		return e
	}
	relations, e := readActivityRows[struct {
		ID                    uint32
		AreaRelationDataGroup []mapRelation
	}](g.excelPath, "Area", "AreaRelationData")
	if e != nil {
		return e
	}
	progress, e := readActivityRows[struct {
		ID                uint32
		SceneProgressInfo []struct {
			NewProgressType int32
			Total           int64
		}
	}](g.excelPath, "Scene", "SceneProgress")
	if e != nil {
		return e
	}
	byArea := indexActivityRows(areas, func(x mapAreaLink) uint32 { return x.ID })
	byUnlock := indexActivityRows(unlocks, func(x mapUnlock) uint32 { return x.ID })
	rel := map[uint32][]mapRelation{}
	scenicAreas := map[uint32]map[uint32]uint32{}
	for _, row := range relations {
		rel[row.ID] = row.AreaRelationDataGroup
	}
	limits := map[uint32]map[int32]uint32{}
	for _, row := range progress {
		limits[row.ID] = map[int32]uint32{}
		for _, p := range row.SceneProgressInfo {
			if p.Total < 0 || p.Total > 1000000 {
				return fmt.Errorf("invalid progress category %d", row.ID)
			}
			limits[row.ID][p.NewProgressType] = uint32(p.Total)
		}
	}
	c := &MapEventCatalog{Areas: map[uint32]map[uint32]bool{}, AreaUnlock: map[uint32]uint32{}, AreaFlags: map[uint32][]uint32{}, CategoryLimits: map[uint32]map[int32]uint32{}, CategoryIDs: map[uint32]map[int32]map[uint32]bool{}, Encounters: map[uint32]map[uint32]bool{}, RiddleScenes: map[uint32]map[uint32]bool{}}
	for _, scene := range scenes {
		c.Areas[scene.ID] = map[uint32]bool{}
		scenicAreas[scene.ID] = map[uint32]uint32{}
		c.Encounters[scene.ID] = map[uint32]bool{}
		c.CategoryLimits[scene.ID] = limits[scene.ProgressID]
		c.CategoryIDs[scene.ID] = map[int32]map[uint32]bool{}
		add := func(kind int32, id uint32) {
			if id == 0 {
				return
			}
			if c.CategoryIDs[scene.ID][kind] == nil {
				c.CategoryIDs[scene.ID][kind] = map[uint32]bool{}
			}
			c.CategoryIDs[scene.ID][kind][id] = true
			if kind == 15 {
				if c.RiddleScenes[id] == nil {
					c.RiddleScenes[id] = map[uint32]bool{}
				}
				c.RiddleScenes[id][scene.ID] = true
			}
		}
		for _, area := range byArea[scene.AreaID].AreaDataGroup {
			c.Areas[scene.ID][area.AreaID] = true
			add(12, area.AreaID)
			u, found := byUnlock[area.UnlockPoolID]
			if found {
				c.AreaUnlock[area.AreaID] = u.Unlock
				for _, x := range u.AreaUnlockDataGroup {
					if x.FlagID != 0 {
						c.AreaFlags[area.AreaID] = append(c.AreaFlags[area.AreaID], x.FlagID)
					}
					if x.BattleEncounterID != 0 {
						c.Encounters[scene.ID][x.BattleEncounterID] = true
					}
				}
			}
			for _, x := range rel[area.RelevancePoolID] {
				if x.ScenicID != 0 {
					scenicAreas[scene.ID][x.ScenicID] = area.AreaID
				}
				for kind, id := range map[int32]uint32{0: x.ScenicID, 2: x.BattleNormalID, 10: x.BattleWeaponID, 11: x.BattleGuideID, 6: x.CollectFileID, 1: x.CollectItemID, 7: x.CollectBookID, 8: x.CollectTapeID, 9: x.CollectPortalID, 5: x.CollectDataID, 14: x.ChallengeID, 15: x.RiddleID} {
					add(kind, id)
				}
			}
		}
	}
	if err := g.indexExploration(c, scenicAreas); err != nil {
		return err
	}
	c.Devices, e = g.regionDevices(areas, rel)
	if e != nil {
		return e
	}
	g.MapEvents = c
	encounters, e := readActivityRows[struct{ ID uint32 }](g.excelPath, "BattleEncounter", "BattleEncounter")
	if e != nil {
		return e
	}
	c.EncounterIDs = map[uint32]bool{}
	for _, row := range encounters {
		if row.ID > 0 {
			c.EncounterIDs[row.ID] = true
		}
	}
	return g.loadCollectionGeometry()
}
func GetMapEvents() *MapEventCatalog {
	if cc == nil {
		return nil
	}
	return cc.MapEvents
}
