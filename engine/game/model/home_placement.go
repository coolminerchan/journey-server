package model

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/db"
	"gucooing/lolo/protocol/proto"
	"maps"
	"slices"
)

// Reconcile an older saved layout on owner login, using the same transaction
// as furniture removal. A free-standing resident has no furniture dependency.
func (s *Player) RepairHomeResidents() proto.StatusCode {
	if s.UserId < PrivateChannelStart {
		return 1
	}
	home := GetSceneGardenData(s.UserId, 9999)
	if home == nil {
		return proto.StatusCode_StatusCode_SysErr
	}
	if home.ReadOnly {
		return 1
	}
	for _, row := range home.PlacedCharacterMap {
		if row == nil || (row.FurnitureId != 0 && home.GardenFurnitureInfoMap[row.FurnitureId] == nil) {
			return s.EditHome(home, func(*SceneGardenData, *Player) proto.StatusCode { return 1 })
		}
	}
	return 1
}

// Mutate only a detached copy until both SQL rows have committed.
func (s *Player) EditHome(home *SceneGardenData, edit func(*SceneGardenData, *Player) proto.StatusCode) proto.StatusCode {
	if home == nil || home.ReadOnly || home.SceneId != 9999 || home.UserId != s.UserId {
		return proto.StatusCode_StatusCode_BadReq
	}
	target := *home
	target.GardenFurnitureInfoMap = maps.Clone(home.GardenFurnitureInfoMap)
	target.PlacedCharacterMap = slices.Clone(home.PlacedCharacterMap)
	if target.GardenFurnitureInfoMap == nil {
		target.GardenFurnitureInfoMap = map[int64]*FurnitureDetailsInfo{}
	}
	_, _, code := s.rewardSnapshotWithCommit(func(shadow *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if code := edit(&target, shadow); code != 1 {
			return nil, nil, code
		}
		// An old house may already exceed today's inventory. Only an increase in
		// the per-template count needs additional unplaced copies.
		before := map[uint32]int{}
		after := map[uint32]int{}
		for _, f := range home.GardenFurnitureInfoMap {
			if f != nil {
				before[f.FurnitureItemId]++
			}
		}
		for _, f := range target.GardenFurnitureInfoMap {
			if f != nil {
				after[f.FurnitureItemId]++
			}
		}
		for id, n := range after {
			if n > before[id] {
				owned := shadow.GetItemModel().GetItemBaseInfo(id)
				if owned == nil || owned.Num < int64(n) || owned.Num < shadow.GetItemModel().GetFurnitureItemInfo(id).Num {
					return nil, nil, proto.StatusCode_StatusCode_FurnitureNumLimit
				}
			}
		}
		kept := target.PlacedCharacterMap[:0]
		for _, row := range target.PlacedCharacterMap {
			if row == nil {
				continue
			}
			if row.FurnitureId != 0 && target.GardenFurnitureInfoMap[row.FurnitureId] == nil {
				shadow.GetCharacterModel().SetPlacedCharacter(row.CharacterId, true)
				continue
			}
			kept = append(kept, row)
		}
		target.PlacedCharacterMap = kept
		return nil, nil, 1
	}, false, func(_, after []byte) error {
		layout, e := json.Marshal(target.GardenFurnitureInfoMap)
		if e != nil {
			return e
		}
		residents, e := json.Marshal(target.PlacedCharacterMap)
		if e != nil {
			return e
		}
		var removed []int64
		for id := range home.GardenFurnitureInfoMap {
			if target.GardenFurnitureInfoMap[id] == nil {
				removed = append(removed, id)
			}
		}
		return db.CommitHomePlacement(s.UserId, home.SceneId, home.DBID, after, layout, residents, removed)
	})
	if code == 1 {
		home.GardenFurnitureInfoMap = target.GardenFurnitureInfoMap
		home.PlacedCharacterMap = target.PlacedCharacterMap
		sceneGardenCache.Set(fmt.Sprintf("%v|%v", home.UserId, home.SceneId), home)
	}
	return code
}
