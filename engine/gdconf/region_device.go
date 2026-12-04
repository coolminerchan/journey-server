package gdconf

import "fmt"

type RegionDevice struct {
	Tiers  map[uint32][]uint32
	Points map[int32]map[uint32]bool
}

func (g *GameConfig) regionDevices(areas []mapAreaLink, relations map[uint32][]mapRelation) (map[uint32]*RegionDevice, error) {
	type tier struct{ Level, MissionPoolID uint32 }
	levels, err := readActivityRows[struct {
		ID                 uint32
		AreaLevelDataGroup []tier
	}](g.excelPath, "Area", "AreaLevelData")
	if err != nil {
		return nil, err
	}
	missions, err := readActivityRows[struct {
		ID                   uint32
		AreaMissionDataGroup []struct{ AchieveConditionID uint32 }
	}](g.excelPath, "Area", "AreaMissionData")
	if err != nil {
		return nil, err
	}
	tiers := map[uint32][]tier{}
	for _, l := range levels {
		tiers[l.ID] = l.AreaLevelDataGroup
	}
	goals := map[uint32][]uint32{}
	for _, m := range missions {
		for _, goal := range m.AreaMissionDataGroup {
			goals[m.ID] = append(goals[m.ID], goal.AchieveConditionID)
		}
	}
	out := map[uint32]*RegionDevice{}
	for _, scene := range areas {
		for _, a := range scene.AreaDataGroup {
			d := &RegionDevice{Tiers: map[uint32][]uint32{}, Points: map[int32]map[uint32]bool{}}
			for _, t := range tiers[a.AreaLevelID] {
				if t.MissionPoolID != 0 && len(goals[t.MissionPoolID]) == 0 {
					return nil, fmt.Errorf("area %d level %d has no mission definitions", a.AreaID, t.Level)
				}
				d.Tiers[t.Level] = goals[t.MissionPoolID]
			}
			if _, ok := d.Tiers[1]; !ok {
				return nil, fmt.Errorf("area %d missing first level", a.AreaID)
			}
			for _, p := range relations[a.RelevancePoolID] {
				for i, id := range []uint32{p.ScenicID, p.CollectFileID, p.CollectItemID, p.CollectBookID, p.CollectTapeID, p.CollectPortalID, p.CollectDataID, p.ChallengeID, p.RiddleID} {
					if id == 0 {
						continue
					}
					kind := int32(i) + 11
					if d.Points[kind] == nil {
						d.Points[kind] = map[uint32]bool{}
					}
					d.Points[kind][id] = true
				}
			}
			out[a.AreaID] = d
		}
	}
	return out, nil
}
