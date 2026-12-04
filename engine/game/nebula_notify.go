package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) nebulaProgressNotice(s *model.Player) {
	if len(s.NebulaDirty) == 0 {
		return
	}
	notice := &proto.AchieveNotice{Status: 1}
	for _, row := range s.NebulaView().AbilityBadgeAchieves {
		if row != nil && s.NebulaDirty[row.AchieveId] {
			notice.Achieves = append(notice.Achieves, row)
		}
	}
	if len(notice.Achieves) > 0 {
		g.send(s, 0, notice)
	}
	s.NebulaDirty = nil
}
