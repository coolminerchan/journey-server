package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Reconstruct only lower bounds actually present in this player's save.
// Catalogue availability/FullAccess never proves collection or completion.
// Captured aggregate counts remain authoritative when larger than this bound.
func (s *Player) observedMoonCount(scene uint32, condition int32) uint64 {
	c := gdconf.GetPreservedWorld()
	if c == nil {
		return 0
	}
	knownScene := false
	for _, a := range c.Areas {
		knownScene = knownScene || a.SceneID == scene
	}
	if !knownScene {
		return 0
	}
	if condition == 104 {
		var n uint64
		for id, def := range gdconf.GetMapDailyDefinitions() {
			if def.SceneID != scene || s.QuestSourceAmbiguous(id) {
				continue
			}
			total := s.mapDailyTotal(id)
			v := uint64(total.CompleteCount)
			if q := s.BaseQuestRecord(id); q != nil && q.Status >= 2 {
				v = max(v, 1)
			}
			n += v
		}
		return n
	}
	if condition == 105 {
		var n uint64
		if s.Dungeon != nil {
			for _, d := range s.Dungeon.SceneDungeons[scene] {
				if d != nil && gdconf.GetDungeonConfigure(d.DungeonID) != nil {
					n += uint64(d.FinishTimes)
				}
			}
		}
		return n
	}
	var local *SceneInfo
	if s.Scene != nil {
		local = s.Scene.SceneMap[scene]
	}
	if local == nil {
		return 0
	}
	if kind, ok := map[int32]proto.ECollectionType{91: 1, 92: 6, 93: 4, 94: 3, 95: 8, 97: 7, 98: 2, 100: 5}[condition]; ok {
		ids := map[uint32]bool{}
		if col := local.Collections[kind]; col != nil {
			for id, row := range col.ItemMap {
				if row != nil {
					ids[id] = true
				}
			}
		}
		if local.Captured != nil {
			for _, col := range local.Captured.Collections {
				if col != nil && col.Type == uint32(kind) {
					for id, row := range col.ItemMap {
						if row != nil {
							ids[id] = true
						}
					}
				}
			}
		}
		return uint64(len(ids))
	}
	if condition == 99 {
		n, _ := s.KnownAreaUnlockCount(scene)
		return uint64(n)
	}
	if kind, ok := map[int32]uint32{107: 0, 108: 3, 109: 2, 110: 1, 111: 4}[condition]; ok {
		if row := local.GatherLimits[kind]; row != nil {
			return uint64(row.GatherNum)
		}
	}
	if condition == 3 {
		ids := map[uint32]bool{}
		for _, b := range local.TreasureBoxs {
			if b != nil && b.State == proto.TreasureBoxState_TreasureBoxState_Open {
				ids[b.Index] = true
			}
		}
		if local.Captured != nil {
			for _, b := range local.Captured.TreasureBoxes {
				if b != nil && b.State == proto.TreasureBoxState_TreasureBoxState_Open {
					ids[b.Index] = true
				}
			}
		}
		return uint64(len(ids))
	}
	if condition == 96 || condition == 103 {
		ids := map[uint32]bool{}
		typ := proto.EMissionType(0)
		if condition == 96 {
			typ = 1
		}
		if local.Captured != nil {
			for _, f := range local.Captured.Flags {
				if f != nil && f.Type == typ && (f.State == 1 || f.FinishTimes > 0) {
					ids[f.BattleId] = true
				}
			}
		}
		return uint64(len(ids))
	}
	if condition == 101 || condition == 102 {
		ids := map[uint32]bool{}
		maps := gdconf.GetMapEvents()
		if maps == nil {
			return 0
		}
		if local.Captured != nil {
			if condition == 101 {
				for _, r := range local.Captured.Challenges {
					if r != nil && r.State == 1 && r.UseTime > 0 && maps.CategoryIDs[scene][14][r.ChallengeId] {
						ids[r.ChallengeId] = true
					}
				}
			}
			if condition == 102 {
				for _, r := range local.Captured.Riddles {
					if r != nil && r.IsWin && maps.RiddleScenes[r.RiddleId][scene] {
						ids[r.RiddleId] = true
					}
				}
			}
		}
		if s.Progress != nil && s.Progress.World != nil {
			if condition == 101 {
				for id, r := range s.Progress.World.Challenges {
					if r != nil && r.State == 1 && r.UseTime > 0 && c.Challenges[id].SceneID == scene {
						ids[id] = true
					}
				}
			}
			// A global riddle snapshot has no scene ID. Ambiguous 3/6 bindings cannot
			// prove a completion in both maps; only an unambiguous binding is counted.
			if condition == 102 {
				for id, r := range s.Progress.World.Riddles {
					if r != nil && r.IsWin && len(maps.RiddleScenes[id]) == 1 && maps.RiddleScenes[id][scene] {
						ids[id] = true
					}
				}
			}
		}
		kind := int32(14)
		if condition == 102 {
			kind = 15
		}
		if ledger := s.SceneCompletions[scene]; ledger != nil {
			for id, done := range ledger.Categories[kind] {
				if done && maps.CategoryIDs[scene][kind][id] {
					ids[id] = true
				}
			}
		}
		return uint64(len(ids))
	}
	return 0
}
