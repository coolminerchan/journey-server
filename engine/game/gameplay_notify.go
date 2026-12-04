package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) notifyDungeonRewards(s *model.Player, items []*proto.ItemDetail) {
	items = projectTreasureItems(s, items)
	g.send(s, 0, &proto.PackNotice{Status: 1, Items: items, IsClearTempPack: s.DungeonRun != nil && s.DungeonRun.Receipt != nil})
	g.notifyAbilityUnlocks(s, items)
	if s.GameplayLevel != nil && hasPositiveExperienceUpdate(items) {
		g.send(s, 0, &proto.PlayerLevelExpNotice{Status: 1, Level: s.GameplayLevel.Level, Exp: s.GameplayLevel.Exp})
	}
	if err := s.SavePlayer(); err != nil {
		log.Game.Errorf("gameplay snapshot failed: %s", err)
	}
}

// A mutation already committed its complete snapshot. Publish the resulting
// inventory/level without queuing a second, lossy or stale player save.
func (g *Game) notifyCommittedRewards(s *model.Player, items []*proto.ItemDetail) {
	g.PackNoticeByItems(s, items)
	if s.GameplayLevel != nil && hasPositiveExperienceUpdate(items) {
		g.send(s, 0, &proto.PlayerLevelExpNotice{Status: 1, Level: s.GameplayLevel.Level, Exp: s.GameplayLevel.Exp})
	}
}

func hasPositiveExperienceUpdate(items []*proto.ItemDetail) bool {
	for _, item := range items {
		info := item.GetMainItem()
		if info.GetItemTag() == proto.EBagItemTag_EBagItemTag_PlayerExp && info.GetBaseItem().GetNum() > 0 {
			return true
		}
	}
	return false
}
