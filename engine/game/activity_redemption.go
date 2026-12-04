package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) UseRedemptionCode(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.UseRedemptionCodeReq)
	rsp := &proto.UseRedemptionCodeRsp{Status: proto.StatusCode_StatusCode_ModuleClose}
	g.runRewardRequest(p, msg, rsp, func() {
		if !gdconf.GetGameplayRules().RedemptionCodesEnabled {
			return
		}
		hash, rewards, status := db.RedemptionPreview(p.UserId, req.Code, time.Now())
		rsp.Status = status
		if status != 1 {
			return
		}
		var changed []*proto.ItemDetail
		rsp.Rewards, changed, rsp.Status = p.OperatorRewards(rewards, func(before, after []byte) error {
			return db.CommitRedemption(p.UserId, hash, time.Now(), before, after)
		})
		if rsp.Status != 1 {
			_, _, why := db.RedemptionPreview(p.UserId, req.Code, time.Now())
			if why != 1 {
				rsp.Status = why
			}
			return
		}
		rsp.Code = req.Code
		g.notifyCommittedRewards(p, changed)
	})
}
