package game

import (
	"fmt"
	"gucooing/lolo/config"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"path/filepath"
	"slices"
	"time"
)

// Protocol timestamps are milliseconds; persistent Started remains Unix seconds.
func activityWindow(p *model.ActivityPeriod) (int64, int64) {
	if p.EndsAt > 0 {
		return p.Started * 1000, p.EndsAt * 1000
	}
	return p.Started * 1000, 4102444800000
}
func (g *Game) activityNotices(s *model.Player) {
	g.activityNoticesAt(s, time.Now())
}

func (g *Game) activityNoticesAt(s *model.Player, now time.Time) {
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return
	}
	s.PrepareActivities(now)
	policy := gdconf.GetActivityPolicy()
	sign := &proto.ActivitySignInDataNotice{Status: proto.StatusCode_StatusCode_Ok}
	pass := &proto.ActivityBattlePassInfoNotice{Status: proto.StatusCode_StatusCode_Ok}
	turn := &proto.ActivityTurntableDataNotice{Status: proto.StatusCode_StatusCode_Ok}
	quest := &proto.ActivityQuestDataNotice{Status: proto.StatusCode_StatusCode_Ok}
	gift := &proto.ActivityGiftDataNotice{Status: proto.StatusCode_StatusCode_Ok}
	regular := &proto.ActivityRegularDataNotice{Status: proto.StatusCode_StatusCode_Ok}
	achieves := map[uint32]uint64{}
	for _, r := range c.ActiveAt(policy, now) {
		p := s.ActivityPeriod(r.ID)
		open, close := activityWindow(p)
		for _, task := range c.ActivityTasks(r) {
			// Pass/gift notices already carry their own quest progress together
			// with claims. A later generic progress event can reopen claimed tasks.
			if r.NewActivityType != 3 && r.NewActivityType != 2 {
				achieves[task.ID] = max(achieves[task.ID], s.ActivityCount(r.ID, task.ID, task.Scope, now))
			}
		}
		switch r.NewActivityType {
		case 1:
			sign.Info = append(sign.Info, &proto.PlayerActivitySignIn{ActivityId: r.ID, OpenTime: open, CloseTime: close, LoginDay: p.LoginDays, RewardId: signBitmap(p), InitTime: p.Started})
		case 3:
			cfg := c.Passes[r.Template()]
			level, current, _ := passLevel(cfg, p.PassExp)
			row := &proto.PlayerActivityBattlePass{ActivityId: r.ID, OpenTime: open, CloseTime: close, Level: level, TotalExp: p.PassExp, CurrentExp: current, WeekExp: p.WeekExp, HasBuy: p.HasBuy || policy.PremiumFree}
			for _, reward := range cfg.BattlePassLevelUps {
				if p.Claims[fmt.Sprintf("free:%d", reward.Level)] {
					row.FreeLvRewardLst = append(row.FreeLvRewardLst, reward.Level)
				}
				if p.Claims[fmt.Sprintf("premium:%d", reward.Level)] {
					row.PaymentLvRewardLst = append(row.PaymentLvRewardLst, reward.Level)
				}
			}
			for _, task := range c.ActivityTasks(r) {
				pass.QuestInfoLst = append(pass.QuestInfoLst, &proto.Achieve{AchieveId: task.ID, Count: s.ActivityCount(r.ID, task.ID, task.Scope, now)})
				if p.Claims[activityClaimKey(task.Scope, task.ID, now)] {
					switch task.Scope {
					case "daily":
						row.DailyAchieveRewardLst = append(row.DailyAchieveRewardLst, task.ID)
					case "weekly":
						row.WeeklyAchieveRewardLst = append(row.WeeklyAchieveRewardLst, task.ID)
					default:
						row.SeasonAchieveRewardLst = append(row.SeasonAchieveRewardLst, task.ID)
					}
				}
			}
			pass.Info = append(pass.Info, row)
		case 6:
			cfg := c.Turntables[r.Template()]
			pool := c.TurntablePools[cfg.TurntablePoolID]
			used := turntableUsed(p, pool)
			row := &proto.PlayerActivityTurntable{ActivityId: r.ID, OpenTime: open, CloseTime: close, SingleDiscount: p.HasTurntableSingleDiscount(), Items: map[uint32]*proto.TurntableItem{}}
			for _, slot := range pool.TurntablePoolItem {
				remain := int32(-1)
				if slot.LimitNum > 0 {
					remain = max(0, slot.LimitNum-int32(used[slot.Index]))
				}
				row.Items[slot.Index] = &proto.TurntableItem{Index: slot.Index, ItemId: slot.ItemID, ItemNum: uint32(slot.ItemNum), RemainCount: remain, IsSpecial: slot.IsSpecial}
			}
			turn.Activities = append(turn.Activities, row)
		case 0:
			row := &proto.PlayerActivityQuest{ActivityId: r.ID, OpenTime: open, CloseTime: close, OpenDay: model.ActivityOpenDay(p, now)}
			for _, task := range c.ActivityTasks(r) {
				if p.Claims[activityClaimKey(task.Scope, task.ID, now)] {
					row.RewardAchieve = append(row.RewardAchieve, task.ID)
				}
			}
			for i := uint32(0); i < 32; i++ {
				if p.Claims[fmt.Sprintf("progress:%d", i)] {
					row.ProgressReward |= 1 << i
				}
			}
			quest.Info = append(quest.Info, row)
		case 2:
			row := &proto.PlayerActivityGift{ActivityId: r.ID, OpenTime: open, CloseTime: close, HasBuy: p.HasBuy || policy.PremiumFree}
			full := false
			if giftConfig := c.Gifts[r.Template()]; giftConfig.ShopID != 0 {
				row.HasBuy, full = giftEntitlement(s, r, giftConfig.ShopID, now)
			}
			for _, task := range c.ActivityTasks(r) {
				gift.QuestInfoLst = append(gift.QuestInfoLst, &proto.Achieve{AchieveId: task.ID, Count: s.ActivityCount(r.ID, task.ID, task.Scope, now)})
				if full || p.Claims[activityClaimKey(task.Scope, task.ID, now)] {
					row.RewardedIdLst = append(row.RewardedIdLst, task.ID)
				}
			}
			gift.Info = append(gift.Info, row)
		case 4:
			cfg := c.Regulars[r.Template()]
			row := &proto.PlayerActivityRegular{ActivityId: r.ID, OpenTime: open, CloseTime: close, Param1: p.WishText != ""}
			for _, group := range []struct {
				id    uint32
				scope string
				out   *[]*proto.ActivityRegularAchieve
			}{{cfg.DailyPoolID, "daily", &row.DailyAchieve}, {cfg.DailyRefreshPoolID, "daily", &row.DailyRefreshAchieve}, {cfg.RandomPoolID, "season", &row.PoolAchieve}, {cfg.PoolID, "season", &row.PoolAchieve}} {
				for _, q := range c.RegularPools[group.id].ActivityRegularPoolItem {
					if q.Days <= model.ActivityOpenDay(p, now) {
						*group.out = append(*group.out, &proto.ActivityRegularAchieve{AchieveId: q.AchieveID, IsReward: p.Claims[activityClaimKey(group.scope, q.AchieveID, now)]})
					}
				}
			}
			// The current native reader routes DailyAchieve through its random-
			// pool setter, which cannot resolve DailyPool task IDs. PoolAchieve
			// independently applies received state by ID. Project only genuinely
			// claimed *current-day* tasks there as compatibility state, while
			// keeping their canonical daily lists, counters and claim scope.
			seen := map[uint32]bool{}
			for _, q := range row.PoolAchieve {
				seen[q.AchieveId] = true
			}
			for _, group := range [][]*proto.ActivityRegularAchieve{row.DailyAchieve, row.DailyRefreshAchieve} {
				for _, q := range group {
					if q.IsReward && !seen[q.AchieveId] {
						row.PoolAchieve = append(row.PoolAchieve, &proto.ActivityRegularAchieve{AchieveId: q.AchieveId, IsReward: true})
						seen[q.AchieveId] = true
					}
				}
			}
			regular.Info = append(regular.Info, row)
		}
	}
	if len(achieves) > 0 {
		notice := &proto.AchieveNotice{Status: proto.StatusCode_StatusCode_Ok}
		for id, count := range achieves {
			notice.Achieves = append(notice.Achieves, &proto.Achieve{AchieveId: id, Count: count})
		}
		g.send(s, 0, notice)
	}
	// Apply reward/claim states after generic counters, so progress refreshes
	// cannot turn an already received reward into an available one.
	g.send(s, 0, sign)
	g.send(s, 0, pass)
	g.send(s, 0, turn)
	g.send(s, 0, quest)
	g.send(s, 0, gift)
	g.send(s, 0, regular)
	s.ActivityDirty = false
}
func (g *Game) activityLogin(s *model.Player) {
	now := time.Now()
	s.ActivityLogin(now)
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return
	}
	policy := gdconf.GetActivityPolicy()
	closed, open := []uint32{}, []uint32{}
	for id, row := range c.Instances {
		if policy.AvailableAt(row, now) && c.SupportedByPolicy(row, policy) {
			open = append(open, id)
		} else {
			closed = append(closed, id)
		}
	}
	// Establish the calendar in the same stable ID order as ActiveAt.
	// Send player-specific windows, progress and rewards after the catalog.
	slices.Sort(closed)
	slices.Sort(open)
	g.send(s, 0, &proto.ActivityChangeNotice{Status: proto.StatusCode_StatusCode_Ok, ActivityId: closed, IsOpen: false})
	g.send(s, 0, &proto.ActivityChangeNotice{Status: proto.StatusCode_StatusCode_Ok, ActivityId: open, IsOpen: true})
	g.koiNotice(s, now)
	g.referralNotices(s, now)
	g.activityNoticesAt(s, now)
	for _, row := range c.ActiveAt(policy, now) {
		if row.NewActivityType == 12 {
			g.sandbagNotice(s, row.ID, policy.EventScope(row.ID))
		}
	}
}
func (g *Game) activityPolicyTick() {
	for id, scope := range g.sandbagDirty {
		delete(g.sandbagDirty, id)
		if _, _, ok := activeActivity(id, 12); !ok || gdconf.GetActivityPolicy().EventScope(id) != scope {
			continue
		}
		for _, p := range g.userMap {
			if p.Online && !p.NetFreeze {
				g.sandbagNotice(p, id, scope)
			}
		}
	}
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return
	}
	changed, err := gdconf.ReloadActivityPolicy(filepath.Join(config.GetResources().DataPath, "ActivityPolicy.json"), c)
	if err != nil || !changed {
		return
	}
	for _, s := range g.userMap {
		if s.Online && !s.NetFreeze {
			g.activityLogin(s)
		}
	}
}
