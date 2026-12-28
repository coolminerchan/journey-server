package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"time"
)

// Also settle after a restart, but never resurrect a disabled or
// unselected historical edition. No private inventory data leaves the server.
func (g *Game) drawLocalKoi(now time.Time) {
	if !gdconf.GetGameplayRules().KoiEnabled {
		return
	}
	k, _, err := model.CurrentKoiSeason(now)
	if err != nil {
		log.Game.Warnf("local koi calendar: %v", err)
		return
	}
	if k.ID != 260326180 || now.Unix() <= k.Deadline {
		return
	}
	rows, err := db.DrawLocalKoi(k.Period(), now)
	if err != nil {
		log.Game.Warnf("local koi draw: %v", err)
		return
	}
	for _, row := range rows {
		if s := g.userMap[row.UserID]; s != nil && s.Online && !s.NetFreeze {
			g.receiveMailNotice(s, row)
		}
	}
}
func (g *Game) koiNotice(p *model.Player, now time.Time) {
	if !gdconf.GetGameplayRules().KoiEnabled {
		return
	}
	g.drawLocalKoi(now)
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
