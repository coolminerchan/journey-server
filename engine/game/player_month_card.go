package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) MonthCardReward(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.MonthCardRewardRsp{}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.ClaimMonthCard(time.Now())
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		if s.MonthCard != nil {
			rsp.MonthCardRewardDays = s.MonthCard.ClaimedDays
		}
	})
}
