package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

func (g *Game) trackReferral(p *model.Player, now time.Time, login bool) {
	if !gdconf.GetGameplayRules().InviteRecallEnabled {
		return
	}
	previous := int64(0)
	if b, ok := db.GetGameBasic(p.UserId); ok {
		previous = b.LastLoginTime
	}
	var scopes []string
	policy := gdconf.GetActivityPolicy()
	for _, row := range gdconf.GetActivityCatalog().ActiveAt(policy, now) {
		if row.NewActivityType == 10 {
			scopes = append(scopes, policy.EventScope(row.ID))
		}
	}
	_ = db.TrackReferralVisit(p.UserId, p.VirtualPaidOrders, previous, now, time.Duration(model.GiftGlobalLimit("ReturningUserJudgement", 15))*24*time.Hour, time.Duration(model.GiftGlobalLimit("ReturningDurationTime", 15))*24*time.Hour, login, scopes)
}
func referralCombat(c *gdconf.ActivityCatalog, row gdconf.ActivityDefinition) string {
	if row.NewActivityType != 11 {
		return ""
	}
	related, ok := c.RelatedActivity(row, 12)
	if !ok {
		return ""
	}
	policy := gdconf.GetActivityPolicy()
	if policy.EventEditions[related.ID] != policy.EventEditions[row.ID] {
		return ""
	}
	return policy.EventScope(related.ID)
}
func (g *Game) referralNotices(p *model.Player, now time.Time) {
	if !gdconf.GetGameplayRules().InviteRecallEnabled {
		return
	}
	c := gdconf.GetActivityCatalog()
	policy := gdconf.GetActivityPolicy()
	counts := map[uint32]uint32{}
	for _, r := range c.ActiveAt(policy, now) {
		if r.NewActivityType != 8 && r.NewActivityType != 10 && r.NewActivityType != 11 {
			continue
		}
		if r.NewActivityType == 11 && !db.ReferralReturning(p.UserId, now) {
			continue
		}
		scope := policy.EventScope(r.ID)
		view, e := db.ReferralView(p.UserId, scope, referralCombat(c, r), now)
		if e != nil {
			continue
		}
		code := ""
		if r.NewActivityType != 11 {
			code, e = db.ReferralCode(scope, r.ID, p.UserId)
			if e != nil {
				continue
			}
		}
		if r.NewActivityType == 11 {
			if paired, ok := c.RelatedActivity(r, 10); ok {
				v, err := db.ReferralView(p.UserId, policy.EventScope(paired.ID), "", now)
				if err == nil {
					view.Bound = v.Bound
				}
			}
		}
		t0, t1 := activityWindow(p.ActivityPeriod(r.ID))
		base := &proto.PlayerActivityBase{ActivityId: r.ID, ActivityType: proto.EActivityType(r.NewActivityType), OpenTime: t0, CloseTime: t1}
		progress := &proto.AchieveNotice{Status: 1}
		for _, task := range c.Referrals[r.Template()].Tasks {
			rule := c.AchieveRules[task.ID]
			progress.Achieves = append(progress.Achieves, &proto.Achieve{AchieveId: task.ID, Count: min(view.Counts[rule.NewAchieveCondition], uint64(max(rule.CountParam, 0)))})
		}
		if len(progress.Achieves) > 0 {
			g.send(p, 0, progress)
		}
		if r.NewActivityType == 8 {
			n := uint32(view.Counts[170])
			counts[r.ID] = n
			g.send(p, 0, &proto.ActivityInviteNotice{Status: 1, Info: []*proto.PlayerActivityInviteData{{Base: base, Invited: n, InvitedTotal: n, BeenInvited: view.Bound, InviteCode: code, RewardedTasks: view.Rewarded}}})
		} else {
			g.send(p, 0, &proto.ActivityRecallNotice{Status: 1, Info: []*proto.PlayerActivityRecallData{{Base: base, BeenInvited: view.Bound, InviteCode: code, RewardedTasks: view.Rewarded}}})
		}
	}
	if len(counts) > 0 {
		var n uint32
		for _, v := range counts {
			n += v
		}
		g.send(p, 0, &proto.ActivityInviteCountUpdateNotice{Status: 1, InvitedTotal: n, InvitedCount: counts})
	}
}
func (g *Game) useReferral(p *model.Player, value string, kind int32) ([]*proto.ItemDetail, proto.StatusCode) {
	if !gdconf.GetGameplayRules().InviteRecallEnabled {
		return nil, proto.StatusCode_StatusCode_ModuleClose
	}
	code, ok := db.FindReferralCode(value)
	if !ok || code.Owner == p.UserId {
		return nil, 1512
	}
	c, r, ok := activeActivity(code.Activity, kind)
	if !ok || code.Scope != gdconf.GetActivityPolicy().EventScope(r.ID) {
		return nil, 1510
	}
	now := time.Now()
	if kind == 10 {
		related, found := c.RelatedActivity(r, 11)
		if !found || !gdconf.GetActivityPolicy().AvailableAt(related, now) || gdconf.GetActivityPolicy().EventEditions[r.ID] != gdconf.GetActivityPolicy().EventEditions[related.ID] || !db.ReferralReturning(p.UserId, now) {
			return nil, 1510
		}
	} else if p.Created.IsZero() || now.Before(p.Created) || now.Sub(p.Created) > 7*24*time.Hour {
		return nil, 1510
	}
	view, e := db.ReferralView(p.UserId, code.Scope, "", now)
	if e != nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	if view.Bound {
		return nil, 1511
	}
	granted, changed, status := p.OperatorRewards(c.Referrals[r.Template()].Binding, func(before, after []byte) error {
		return db.CommitReferral(p.UserId, code.Scope, code.Owner, p.VirtualPaidOrders, 0, now, before, after)
	})
	if status == 1 {
		g.notifyCommittedRewards(p, changed)
		g.referralNotices(p, now)
		if other := g.GetUser(code.Owner); other != nil && other.Online {
			g.referralNotices(other, now)
		}
	}
	return granted, status
}
func (g *Game) InviteCodeUse(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.InviteCodeUseReq)
	rsp := &proto.InviteCodeUseRsp{}
	g.runRewardRequest(p, msg, rsp, func() { rsp.Rewards, rsp.Status = g.useReferral(p, req.Code, 8) })
}
func (g *Game) RecallCodeUse(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.RecallCodeUseReq)
	rsp := &proto.RecallCodeUseRsp{}
	g.runRewardRequest(p, msg, rsp, func() { rsp.Rewards, rsp.Status = g.useReferral(p, req.Code, 10) })
}
func (g *Game) claimReferral(p *model.Player, id, goal uint32, invite bool) ([]*proto.ItemDetail, proto.StatusCode) {
	if !gdconf.GetGameplayRules().InviteRecallEnabled {
		return nil, proto.StatusCode_StatusCode_ModuleClose
	}
	c := gdconf.GetActivityCatalog()
	r, ok := c.Instances[id]
	now := time.Now()
	if !ok || invite && r.NewActivityType != 8 || !invite && (r.NewActivityType != 10 && r.NewActivityType != 11) {
		return nil, 1510
	}
	policy := gdconf.GetActivityPolicy()
	if !policy.AvailableAt(r, now) || !c.SupportedByPolicy(r, policy) || r.NewActivityType == 11 && !db.ReferralReturning(p.UserId, now) {
		return nil, 1510
	}
	scope := policy.EventScope(id)
	view, e := db.ReferralView(p.UserId, scope, referralCombat(c, r), now)
	if e != nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	if slices.Contains(view.Rewarded, goal) {
		return nil, 1513
	}
	for _, task := range c.Referrals[r.Template()].Tasks {
		if task.ID != goal || len(task.Rewards) == 0 {
			continue
		}
		rule := c.AchieveRules[goal]
		if rule.CountParam <= 0 || view.Counts[rule.NewAchieveCondition] < uint64(rule.CountParam) || task.Previous != 0 && !slices.Contains(view.Rewarded, task.Previous) {
			return nil, 1514
		}
		granted, changed, status := p.OperatorRewards(task.Rewards, func(before, after []byte) error {
			return db.CommitReferral(p.UserId, scope, 0, 0, goal, now, before, after)
		})
		if status == 1 {
			g.notifyCommittedRewards(p, changed)
			g.referralNotices(p, now)
		}
		return granted, status
	}
	return nil, proto.StatusCode_StatusCode_CfgNotFound
}
func (g *Game) ActivityInviteRewardClaim(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityInviteRewardClaimReq)
	rsp := &proto.ActivityInviteRewardClaimRsp{ActivityId: req.ActivityId, ConditionId: req.ConditionId}
	g.runRewardRequest(p, msg, rsp, func() { rsp.Rewards, rsp.Status = g.claimReferral(p, req.ActivityId, req.ConditionId, true) })
}
func (g *Game) ActivityRecallRewardClaim(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityRecallRewardClaimReq)
	rsp := &proto.ActivityRecallRewardClaimRsp{ActivityId: req.ActivityId, ConditionId: req.ConditionId}
	g.runRewardRequest(p, msg, rsp, func() { rsp.Rewards, rsp.Status = g.claimReferral(p, req.ActivityId, req.ConditionId, false) })
}
