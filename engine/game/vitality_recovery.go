package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) ensureVitalityRecovery(s *model.Player, now time.Time, notify bool) proto.StatusCode {
	if !s.VitalityRecoveryDue(now) {
		return 1
	}
	_, changed, code := s.WorldRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return staged.RecoverVitalityAt(now)
	})
	if code == 1 && notify && len(changed) > 0 {
		g.PackNoticeByItems(s, changed)
	}
	return code
}
