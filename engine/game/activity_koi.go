package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) koiNotice(p *model.Player, now time.Time) {
	if !gdconf.GetGameplayRules().KoiEnabled {
		return
	}
	changed, code := p.SettleKoi(now)
	if code == 1 && len(changed) > 0 {
		g.notifyCommittedRewards(p, changed)
	}
	k, active, e := model.CurrentKoiSeason(now)
	if e != nil || !active {
		return
	}
	info := &proto.PlayerActivityKoiData{Base: &proto.PlayerActivityBase{ActivityId: k.ID, ActivityType: 13, OpenTime: k.Open * 1000, CloseTime: k.Close * 1000}, NextRewardPaymentNum: k.Config.Params1}
	if a := p.Koi[k.Scope]; a != nil {
		info.Codes = append([]string(nil), a.Codes...)
		info.TotalPaymentNum = uint32(a.PaidFen / 100)
		if a.Issued >= k.Config.Params4 {
			info.NextRewardPaymentNum = 0
		} else {
			info.NextRewardPaymentNum = (a.Issued/k.Config.Params3 + 1) * k.Config.Params1
		}
	}
	g.send(p, 0, &proto.ActivityKoiNotice{Status: 1, Info: []*proto.PlayerActivityKoiData{info}})
}
func (g *Game) ActivityKoiUseItem(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityKoiUseItemReq)
	rsp := &proto.ActivityKoiUseItemRsp{Status: proto.StatusCode_StatusCode_ModuleClose}
	g.runRewardRequest(p, msg, rsp, func() {
		now := time.Now()
		k, active, e := model.CurrentKoiSeason(now)
		if e != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return
		}
		if !active || k.ID != req.ActivityId {
			return
		}
		var changed []*proto.ItemDetail
		rsp.Codes, changed, rsp.Status = p.UseKoiNumbers(k, req.Num, now)
		if rsp.Status != 1 {
			return
		}
		rsp.ActivityId, rsp.Num = k.ID, req.Num
		g.notifyCommittedRewards(p, changed)
		g.koiNotice(p, now)
	})
}
