package game

import (
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"strconv"
	"strings"
	"time"
)

func activeActivity(id uint32, kind int32) (*gdconf.ActivityCatalog, gdconf.ActivityDefinition, bool) {
	c := gdconf.GetActivityCatalog()
	if c == nil || !gdconf.GetActivityPolicy().Enabled(id) {
		return c, gdconf.ActivityDefinition{}, false
	}
	r, ok := c.Instances[id]
	return c, r, ok && r.NewActivityType == kind && c.SupportedByPolicy(r, gdconf.GetActivityPolicy()) && gdconf.GetActivityPolicy().AvailableAt(r, time.Now())
}
func activityClaimKey(scope string, id uint32, now time.Time) string {
	return fmt.Sprintf("%s:%d", model.ActivityScope(scope, now), id)
}
func activityTaskComplete(s *model.Player, id uint32, task gdconf.ActivityTask, now time.Time) bool {
	rule := gdconf.GetAchieveConfigure(task.ID)
	return rule != nil && rule.CountParam > 0 && s.ActivityCount(id, task.ID, task.Scope, now) >= uint64(rule.CountParam)
}
func claimActivity(s *model.Player, id uint32, keys []string, rewards []gdconf.ActivityReward) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if len(keys) == 0 || len(rewards) == 0 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	for _, key := range keys {
		if s.ActivityPeriod(id).Claims[key] {
			return nil, nil, proto.StatusCode_StatusCode_BattlePassQuestRewarded
		}
	}
	return s.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
		for _, key := range keys {
			if p.ActivityPeriod(id).Claims[key] {
				return proto.StatusCode_StatusCode_BattlePassQuestRewarded
			}
			p.ActivityPeriod(id).Claims[key] = true
		}
		return proto.StatusCode_StatusCode_Ok
	})
}
func (g *Game) activityGranted(s *model.Player, changed []*proto.ItemDetail, status proto.StatusCode) {
	if status == proto.StatusCode_StatusCode_Ok {
		g.PackNoticeByItems(s, changed)
		s.SetActiveTime()
		g.activityNotices(s)
	}
}
func (g *Game) ActivitySignIn(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivitySignInReq)
	rsp := &proto.ActivitySignInRsp{Status: proto.StatusCode_StatusCode_ActivityClose, Day: req.Day}
	defer g.send(s, msg.PacketId, rsp)
	c, r, ok := activeActivity(req.ActivityId, 1)
	if !ok {
		return
	}
	s.ActivityLogin(time.Now())
	rsp.Status = proto.StatusCode_StatusCode_BadReq
	if req.Day == 0 || req.Day > 31 || req.Day > s.ActivityPeriod(r.ID).LoginDays {
		return
	}
	for _, day := range c.Signs[r.Template()].ActivitySignItem {
		if day.Days != req.Day {
			continue
		}
		items, changed, status := claimActivity(s, r.ID, []string{fmt.Sprintf("sign:%d", req.Day)}, day.ActivitySignRewardItem)
		rsp.Status = status
		rsp.Rewards = items
		rsp.RewardId = signBitmap(s.ActivityPeriod(r.ID))
		g.activityGranted(s, changed, status)
		return
	}
}
func signBitmap(p *model.ActivityPeriod) uint32 {
	var n uint32
	for day := uint32(1); day < 32; day++ {
		if p.Claims[fmt.Sprintf("sign:%d", day)] {
			n |= 1 << day
		}
	}
	return n
}

func passLevel(p gdconf.PassDefinition, total uint32) (level, current, max uint32) {
	if len(p.BattlePassLevelUps) == 0 {
		return 0, 0, 0
	}
	level = p.BattlePassLevelUps[0].Level
	current = total
	advancing := true
	for i, row := range p.BattlePassLevelUps {
		if i == 0 {
			continue
		}
		max += row.Exp
		if advancing && current >= row.Exp && row.Exp > 0 {
			current -= row.Exp
			level = row.Level
		} else {
			advancing = false
		}
	}
	if level == p.BattlePassLevelUps[len(p.BattlePassLevelUps)-1].Level {
		current = 0
	}
	return
}
func claimPassLevels(s *model.Player, id uint32, keys []string, rewards []gdconf.ActivityReward) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return claimActivity(p, id, keys, rewards)
	})
}

func (g *Game) GetActivityBattlePassLevelReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetActivityBattlePassLevelRewardReq)
	rsp := &proto.GetActivityBattlePassLevelRewardRsp{Status: proto.StatusCode_StatusCode_ActivityClose}
	defer g.send(s, msg.PacketId, rsp)
	c, r, ok := activeActivity(req.ActivityBattlePassId, 3)
	if !ok {
		return
	}
	s.PrepareActivities(time.Now())
	p := s.ActivityPeriod(r.ID)
	cfg := c.Passes[r.Template()]
	level, _, _ := passLevel(cfg, p.PassExp)
	// The original client's one-click action sends level=0 and free=false.
	// Collect both unlocked tracks, skipping already claimed/future rewards.
	if req.Level == 0 {
		rewards := []gdconf.ActivityReward{}
		keys := []string{}
		for _, row := range cfg.BattlePassLevelUps {
			if row.Level > level {
				continue
			}
			for index, reward := range row.BattlePassReward {
				if index > 1 || (index == 1 && !p.HasBuy && !gdconf.GetActivityPolicy().PremiumFree) {
					continue
				}
				track := "free"
				if index == 1 {
					track = "premium"
				}
				key := fmt.Sprintf("%s:%d", track, row.Level)
				if !p.Claims[key] {
					keys = append(keys, key)
					rewards = append(rewards, reward)
				}
			}
		}
		if len(keys) == 0 {
			rsp.Status = proto.StatusCode_StatusCode_Ok
			g.activityNotices(s)
			return
		}
		items, changed, status := claimPassLevels(s, r.ID, keys, rewards)
		rsp.Status = status
		rsp.Rewards = items
		g.activityGranted(s, changed, status)
		return
	}
	if req.Level > level {
		rsp.Status = proto.StatusCode_StatusCode_BattlePassLevelLimit
		return
	}
	if !req.IsGetFreeReward && !p.HasBuy && !gdconf.GetActivityPolicy().PremiumFree {
		rsp.Status = proto.StatusCode_StatusCode_BattlePassNotBuy
		return
	}
	index := 0
	key := "free"
	if !req.IsGetFreeReward {
		index = 1
		key = "premium"
	}
	rsp.Status = proto.StatusCode_StatusCode_BadReq
	for _, row := range cfg.BattlePassLevelUps {
		if row.Level != req.Level {
			continue
		}
		if len(row.BattlePassReward) <= index {
			return
		}
		claimKey := fmt.Sprintf("%s:%d", key, req.Level)
		if p.Claims[claimKey] {
			rsp.Status = proto.StatusCode_StatusCode_BattlePassLvRewarded
			return
		}
		items, changed, status := claimPassLevels(s, r.ID, []string{claimKey}, []gdconf.ActivityReward{row.BattlePassReward[index]})
		rsp.Status = status
		rsp.Rewards = items
		g.activityGranted(s, changed, status)
		return
	}
}

// claimPassTasks handles the original client sentinel achieve_id=0 separately
// from level=0. This path only adds task XP and never grants item rewards.
func claimPassTasks(s *model.Player, c *gdconf.ActivityCatalog, r gdconf.ActivityDefinition, id uint32, now time.Time) (uint32, proto.StatusCode) {
	s.PrepareActivities(now)
	state := s.ActivityPeriod(r.ID)
	cfg := c.Passes[r.Template()]
	_, _, maximum := passLevel(cfg, state.PassExp)
	selected := []gdconf.ActivityTask{}
	seen := map[string]bool{}
	for _, task := range c.ActivityTasks(r) {
		if id != 0 && id != task.ID {
			continue
		}
		key := activityClaimKey(task.Scope, task.ID, now)
		if seen[key] {
			continue
		}
		seen[key] = true
		if state.Claims[key] {
			if id != 0 {
				return 0, proto.StatusCode_StatusCode_BattlePassQuestRewarded
			}
			continue
		}
		if !activityTaskComplete(s, r.ID, task, now) {
			if id != 0 {
				return 0, proto.StatusCode_StatusCode_QuestNotFinish
			}
			continue
		}
		selected = append(selected, task)
	}
	if len(selected) == 0 {
		if id == 0 {
			return 0, proto.StatusCode_StatusCode_RepeatGetReward
		}
		return 0, proto.StatusCode_StatusCode_BadReq
	}
	remaining := uint32(0)
	if state.PassExp < maximum {
		remaining = maximum - state.PassExp
	}
	if cfg.MaxExp > 0 {
		remaining = min(remaining, cfg.MaxExp-min(cfg.MaxExp, state.WeekExp))
	}
	if remaining == 0 {
		if state.PassExp >= maximum {
			return 0, proto.StatusCode_StatusCode_BattlePassMaxLevel
		}
		return 0, proto.StatusCode_StatusCode_BattlePassLevelLimit
	}
	added := uint32(0)
	for _, task := range selected {
		if remaining == 0 {
			break
		}
		gain := min(task.Exp, remaining)
		if gain == 0 {
			continue
		}
		state.Claims[activityClaimKey(task.Scope, task.ID, now)] = true
		added += gain
		remaining -= gain
	}
	state.PassExp += added
	state.WeekExp += added
	if added > 0 {
		s.SetActiveTime()
	}
	return added, proto.StatusCode_StatusCode_Ok
}
func (g *Game) GetActivityBattlePassQuestReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetActivityBattlePassQuestRewardReq)
	rsp := &proto.GetActivityBattlePassQuestRewardRsp{Status: proto.StatusCode_StatusCode_ActivityClose}
	defer g.send(s, msg.PacketId, rsp)
	c, r, ok := activeActivity(req.ActivityBattlePassId, 3)
	if !ok {
		return
	}
	now := time.Now()
	var earned uint32
	_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		p.PrepareActivities(now)
		added, status := claimPassTasks(p, c, r, req.AchieveId, now)
		earned = added
		return nil, nil, status
	})
	if rsp.Status == proto.StatusCode_StatusCode_Ok {
		rsp.AddExp = earned
	}
	state := s.ActivityPeriod(r.ID)
	rsp.CurrentTotalExp = state.PassExp
	rsp.CurrentWeekExp = state.WeekExp
	rsp.CurrentLv, rsp.CurrentExp, _ = passLevel(c.Passes[r.Template()], state.PassExp)
	if rsp.Status == proto.StatusCode_StatusCode_Ok {
		g.activityNotices(s)
	}
}
func (g *Game) ActivityBattlePassBuyExp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityBattlePassBuyExpReq)
	rsp := &proto.ActivityBattlePassBuyExpRsp{Status: proto.StatusCode_StatusCode_ActivityClose, ActivityBattlePassId: req.ActivityBattlePassId}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
	}()
	c, r, ok := activeActivity(req.ActivityBattlePassId, 3)
	if !ok {
		return
	}
	cfg := c.Passes[r.Template()]
	// Use the preserved table's local currency cost, never a publisher purchase endpoint.
	currency, cost, experience, valid := passExpPurchase()
	if !valid {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	_, changed, status := s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		shadow.PrepareActivities(time.Now())
		state := shadow.ActivityPeriod(r.ID)
		_, _, maximum := passLevel(cfg, state.PassExp)
		if state.PassExp >= maximum {
			return nil, nil, proto.StatusCode_StatusCode_BattlePassMaxLevel
		}
		add := min(experience, maximum-state.PassExp)
		return shadow.ActivityTransaction(map[uint32]int64{currency: cost}, nil, func(p *model.Player) proto.StatusCode {
			p.ActivityPeriod(r.ID).PassExp += add
			return proto.StatusCode_StatusCode_Ok
		})
	})
	rsp.Status = status
	if status == proto.StatusCode_StatusCode_Ok {
		rsp.TotalExp = s.ActivityPeriod(r.ID).PassExp
		rsp.BattlePassLv, rsp.CurrentExp, _ = passLevel(cfg, rsp.TotalExp)
		g.activityGranted(s, changed, status)
	}
}
func passExpPurchase() (uint32, int64, uint32, bool) {
	cfg := gdconf.GetGlobalConfigConfigure("BattlePass_BuyExp_Currency")
	if cfg == nil || len(cfg.Values) != 1 {
		return 0, 0, 0, false
	}
	parts := strings.Split(cfg.Values[0], ":")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	id, e1 := strconv.ParseUint(parts[0], 10, 32)
	cost, e2 := strconv.ParseInt(parts[1], 10, 64)
	exp, e3 := strconv.ParseUint(parts[2], 10, 32)
	return uint32(id), cost, uint32(exp), e1 == nil && e2 == nil && e3 == nil && id > 0 && cost > 0 && cost < 1000000 && exp > 0
}
func (g *Game) ActivityGiftReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityGiftRewardReq)
	rsp := &proto.ActivityGiftRewardRsp{Status: proto.StatusCode_StatusCode_ActivityClose}
	defer g.send(s, msg.PacketId, rsp)
	c, r, ok := activeActivity(req.ActivityId, 2)
	if !ok {
		return
	}
	now := time.Now()
	s.PrepareActivities(now)
	rsp.Status = proto.StatusCode_StatusCode_BadReq
	if gift := c.Gifts[r.Template()]; gift.ShopID != 0 {
		purchased, full := giftEntitlement(s, r, gift.ShopID, now)
		if !purchased {
			rsp.Status = proto.StatusCode_StatusCode_BattlePassNotBuy
			return
		}
		if full {
			rsp.Status = proto.StatusCode_StatusCode_AlreadyGotReward
			return
		}
	} else if !gdconf.GetActivityPolicy().PremiumFree && !s.ActivityPeriod(r.ID).HasBuy {
		rsp.Status = proto.StatusCode_StatusCode_BattlePassNotBuy
		return
	}
	for _, q := range c.Gifts[r.Template()].ActivityGiftItem {
		if q.AchieveID != req.AchieveId {
			continue
		}
		task := gdconf.ActivityTask{ID: q.AchieveID}
		if !activityTaskComplete(s, r.ID, task, now) {
			return
		}
		items, changed, status := s.WorldRewardSnapshot(func(next *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			return claimActivity(next, r.ID, []string{activityClaimKey("", q.AchieveID, now)}, q.AActivityGiftRewardItem)
		})
		rsp.Rewards = items
		rsp.Status = status
		g.activityGranted(s, changed, status)
		return
	}
}
func (g *Game) ActivityQuestReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityQuestRewardReq)
	rsp := &proto.ActivityQuestRewardRsp{Status: proto.StatusCode_StatusCode_ActivityClose, Param: req.Param, IsProgress: req.IsProgress}
	defer g.send(s, msg.PacketId, rsp)
	c, r, ok := activeActivity(req.ActivityId, 0)
	if !ok {
		return
	}
	now := time.Now()
	s.PrepareActivities(now)
	cfg := c.Quests[r.Template()]
	rsp.Status = proto.StatusCode_StatusCode_BadReq
	rewards := []gdconf.ActivityReward{}
	keys := []string{}
	if req.IsProgress {
		if req.Param >= 32 {
			return
		}
		for _, row := range c.ProgressRewards[cfg.ActivityQuestRewardID].ActivityQuestRewardItem {
			if row.Index != req.Param {
				continue
			}
			item := s.GetItemModel().GetItemBaseInfo(row.ConditionItemID)
			if item == nil || item.Num < row.ConditionItemNum {
				return
			}
			rewards = append(rewards, gdconf.ActivityReward{ItemID: row.RewardItemID, ItemNum: row.RewardItemNum})
			keys = append(keys, fmt.Sprintf("progress:%d", row.Index))
		}
	}
	if !req.IsProgress {
		if req.Param == 0 || req.Param > model.ActivityOpenDay(s.ActivityPeriod(r.ID), now) {
			return
		}
		for _, row := range cfg.ActivityQuestAchieveItems {
			key := activityClaimKey("", row.AchieveID, now)
			if row.Days == req.Param && !s.ActivityPeriod(r.ID).Claims[key] && activityTaskComplete(s, r.ID, gdconf.ActivityTask{ID: row.AchieveID}, now) {
				keys = append(keys, key)
				rewards = append(rewards, row.ActivityQuestItem...)
			}
		}
	}
	items, changed, status := claimActivity(s, r.ID, keys, rewards)
	rsp.Status = status
	rsp.Rewards = items
	for i := uint32(0); i < 32; i++ {
		if s.ActivityPeriod(r.ID).Claims[fmt.Sprintf("progress:%d", i)] {
			rsp.RewardId |= 1 << i
		}
	}
	g.activityGranted(s, changed, status)
}
func (g *Game) ActivityRegularReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityRegularRewardReq)
	rsp := &proto.ActivityRegularRewardRsp{Status: proto.StatusCode_StatusCode_ActivityClose, Param: req.Param, PoolType: req.PoolType}
	defer g.send(s, msg.PacketId, rsp)
	if msg.PacketId != 0 {
		if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
			if previous, ok := cached.(*proto.ActivityRegularRewardRsp); ok {
				restoreReply(rsp, previous)
			}
			return
		}
	}
	c, r, ok := activeActivity(req.ActivityId, 4)
	if !ok {
		return
	}
	items, changed, status := claimRegularActivity(s, c, r, req, time.Now())
	rsp.Rewards, rsp.Status = items, status
	if status == 1 && msg.PacketId != 0 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	g.activityGranted(s, changed, status)
	if status == proto.StatusCode_StatusCode_AlreadyGotReward {
		// Resynchronize the authoritative claim state without replaying rewards.
		g.activityNotices(s)
	}
}

// Regular activity tasks are not battle-pass tasks. Commit the claim and its
// item grant together before publishing either to the live player or client.
func claimRegularActivity(s *model.Player, c *gdconf.ActivityCatalog, r gdconf.ActivityDefinition, req *proto.ActivityRegularRewardReq, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if (req.Param == 80509301 || req.Param == 80509401) && c.LocalSpendEvent(r) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	cfg := c.Regulars[r.Template()]
	pool := uint32(0)
	scope := "season"
	switch req.PoolType {
	case 1:
		pool = cfg.DailyPoolID
		scope = "daily"
	case 2:
		pool = cfg.RandomPoolID
	case 3:
		pool = cfg.PoolID
	case 4:
		pool = cfg.DailyRefreshPoolID
		scope = "daily"
	}
	for _, row := range c.RegularPools[pool].ActivityRegularPoolItem {
		if row.AchieveID != req.Param {
			continue
		}
		return s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			shadow.PrepareActivities(now)
			key := activityClaimKey(scope, row.AchieveID, now)
			if shadow.ActivityPeriod(r.ID).Claims[key] {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			if row.Days > model.ActivityOpenDay(shadow.ActivityPeriod(r.ID), now) || !activityTaskComplete(shadow, r.ID, gdconf.ActivityTask{ID: row.AchieveID, Scope: scope}, now) {
				return nil, nil, proto.StatusCode_StatusCode_QuestNotFinish
			}
			return claimActivity(shadow, r.ID, []string{key}, row.ActivityRegularPoolRewardItem)
		})
	}
	return nil, nil, proto.StatusCode_StatusCode_BadReq
}
