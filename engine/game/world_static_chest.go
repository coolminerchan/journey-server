package game

import (
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
)

// Historical saves used BoxId (a shared template) as the map key. Reindex only
// the records actually present, preserving every instance and claim; never
// infer that other instances of the same template have also been collected.
func indexedWorldChests(scene *model.SceneInfo) (map[uint32]*model.TreasureBox, error) {
	boxes := scene.GetTreasurBoxs()
	indexed := make(map[uint32]*model.TreasureBox, len(boxes))
	changed := false
	for key, box := range boxes {
		if box == nil {
			return nil, fmt.Errorf("world chest record is nil")
		}
		if prior := indexed[box.Index]; prior != nil && prior != box {
			return nil, fmt.Errorf("world chest index %d is ambiguous", box.Index)
		}
		indexed[box.Index] = box
		if key != box.Index {
			changed = true
		}
	}
	// A failed reward/lookup must not rewrite the save just to normalize keys.
	// The caller commits this canonical map only when adding a new instance.
	if changed {
		return indexed, nil
	}
	return boxes, nil
}

// SceneDataNotice is a complete scene snapshot. Reuse its established builder
// for this player; a partial box-only snapshot could reset unrelated state.
func (g *Game) refreshStaticChestState(s *model.Player) {
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.channelInfo == nil || sp.CurScene == nil {
		return
	}
	if _, ok := sp.CurScene.(*model.ScenePlayerInfo); !ok {
		return
	}
	c := sp.channelInfo
	if c.SceneInfo == nil || c.SceneInfo.SceneId != sp.CurScene.GetSceneId() || c.sceneGardenData == nil || g.worldTask == nil {
		return
	}
	g.send(s, 0, &proto.SceneDataNotice{Status: 1, Data: c.GetPbSceneData(sp)})
}
