package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
)

func (g *Game) ensureAutomaticFurniture(s *model.Player, notify bool) {
	c := gdconf.GetFurnitureGrantCatalog()
	if c == nil || !c.AutoGrant {
		return
	}
	changed, err := s.EnsureFurnitureGrant(c)
	if err != nil {
		log.Game.Warnf("家园家具补充下次重试: %s", err)
		return
	}
	if notify && len(changed) > 0 {
		g.PackNoticeByItems(s, changed)
	}
}
