package game

import (
	"slices"

	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
)

// Keep the visibility sent to this scene instance separate from persistent
// battle history. A full scene notice always replaces the comparison base.
func (sp *ScenePlayer) replaceSceneFlags(scene uint32, flags []uint32) []uint32 {
	if sp == nil {
		return nil
	}
	world, ok := sp.CurScene.(*model.ScenePlayerInfo)
	if !ok || world.SceneId != scene {
		return nil
	}
	return world.SwapVisibleFlags(scene, flags)
}

// Invoked only after a successful state commit. A QuestNotice updates the
// tracker but does not refresh the Unity scene controllers or minimap.
func (g *Game) sendSceneFlagChanges(s *model.Player) {
	scene := g.worldHistoryScene(s)
	if scene == 0 {
		return
	}
	next := s.AvailableFlagIDs(scene)
	prev := g.getWordInfo().getScenePlayer(s).replaceSceneFlags(scene, next)
	if slices.Equal(prev, next) {
		return
	}
	var remove, add []uint32
	for _, id := range prev {
		if !slices.Contains(next, id) {
			remove = append(remove, id)
		}
	}
	for _, id := range next {
		if !slices.Contains(prev, id) {
			add = append(add, id)
		}
	}
	if len(remove) != 0 {
		g.send(s, 0, &proto.FlagUnLockRemoveNotice{Status: 1, FlagIds: remove})
	}
	if len(add) != 0 {
		g.send(s, 0, &proto.FlagUnlockAddNotice{Status: 1, FlagIds: add})
	}
}
