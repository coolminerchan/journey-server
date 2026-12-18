package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"time"
)

func (g *Game) AbyssInfo(s *model.Player, msg *alg.GameMsg) {
	g.send(s, msg.PacketId, s.AbyssResponse(time.Now()))
	g.journeyAbyssNotice(s)
}
