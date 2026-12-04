package model

import (
	"fmt"
	"google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	wire "gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

func activityUnixSeconds(timestamp int64) int64 {
	if timestamp > 100000000000 {
		return timestamp / 1000
	}
	return timestamp
}

// Import only observed server state. No missing season is marked complete.
func (s *Player) ImportActivityMessage(message proto.Message) {
	now := time.Now()
	switch m := message.(type) {
	case *wire.BlessTreeNotice:
		if s.BlessingTrees == nil {
			s.BlessingTrees = map[uint32][]uint32{}
		}
		for id, tree := range m.Tress {
			if tree == nil {
				continue
			}
			for _, node := range tree.TreeIds {
				if node != 0 && !slices.Contains(s.BlessingTrees[id], node) {
					s.BlessingTrees[id] = append(s.BlessingTrees[id], node)
				}
			}
		}
	case *wire.BlessTreeRsp:
		if m.Status == 1 && m.Tress != nil {
			s.ImportActivityMessage(&wire.BlessTreeNotice{Tress: map[uint32]*wire.PlayerBlessTreeInfo{m.DefId: m.Tress}})
		}
	case *wire.ActivitySignInDataNotice:
		for _, row := range m.Info {
			if row == nil || row.ActivityId == 0 {
				continue
			}
			p := s.ActivityPeriod(row.ActivityId)
			p.Started = activityUnixSeconds(row.InitTime)
			p.LoginDays = max(p.LoginDays, row.LoginDay)
			p.LastLoginDay = ActivityDay(now)
			for i := uint32(1); i < 32; i++ {
				if row.RewardId&(1<<i) != 0 {
					p.Claims[fmt.Sprintf("sign:%d", i)] = true
				}
			}
		}
	case *wire.ActivityBattlePassInfoNotice:
		for _, row := range m.Info {
			if row == nil || row.ActivityId == 0 {
				continue
			}
			p := s.ActivityPeriod(row.ActivityId)
			p.Started = activityUnixSeconds(row.OpenTime)
			p.PassExp = max(p.PassExp, row.TotalExp)
			p.WeekExp = max(p.WeekExp, row.WeekExp)
			p.Week = ActivityWeek(now)
			p.HasBuy = p.HasBuy || row.HasBuy
			for _, group := range []struct {
				scope string
				ids   []uint32
			}{{"daily", row.DailyAchieveRewardLst}, {"weekly", row.WeeklyAchieveRewardLst}, {"season", row.SeasonAchieveRewardLst}, {"free", row.FreeLvRewardLst}, {"premium", row.PaymentLvRewardLst}} {
				for _, id := range group.ids {
					scope := group.scope
					if scope != "free" && scope != "premium" {
						scope = ActivityScope(scope, now)
					}
					p.Claims[fmt.Sprintf("%s:%d", scope, id)] = true
				}
			}
			for _, q := range m.QuestInfoLst {
				if q != nil {
					for _, scope := range []string{"daily", "weekly", "season"} {
						key := fmt.Sprintf("%s:%d", ActivityScope(scope, now), q.AchieveId)
						p.TaskCounters[key] = max(p.TaskCounters[key], q.Count)
					}
				}
			}
		}
	case *wire.ActivityTurntableDataNotice:
		for _, row := range m.Activities {
			if row == nil || row.ActivityId == 0 {
				continue
			}
			p := s.ActivityPeriod(row.ActivityId)
			p.Started = activityUnixSeconds(row.OpenTime)
			p.TurntableRemaining = map[uint32]int32{}
			for id, item := range row.Items {
				if item != nil {
					p.TurntableRemaining[id] = item.RemainCount
				}
			}
			p.TurntableStarted = !row.SingleDiscount
			discount := row.SingleDiscount
			p.TurntableSingleDiscount = &discount
		}
	case *wire.ActivityQuestDataNotice:
		for _, row := range m.Info {
			if row == nil || row.ActivityId == 0 {
				continue
			}
			p := s.ActivityPeriod(row.ActivityId)
			p.Started = activityUnixSeconds(row.OpenTime)
			p.LoginDays = max(p.LoginDays, row.OpenDay)
			for _, id := range row.RewardAchieve {
				p.Claims[fmt.Sprintf("season:%d", id)] = true
			}
			for i := uint32(0); i < 32; i++ {
				if row.ProgressReward&(1<<i) != 0 {
					p.Claims[fmt.Sprintf("progress:%d", i)] = true
				}
			}
		}
	case *wire.ActivityGiftDataNotice:
		for _, row := range m.Info {
			if row == nil || row.ActivityId == 0 {
				continue
			}
			p := s.ActivityPeriod(row.ActivityId)
			p.Started = activityUnixSeconds(row.OpenTime)
			p.HasBuy = p.HasBuy || row.HasBuy
			for _, id := range row.RewardedIdLst {
				p.Claims[fmt.Sprintf("season:%d", id)] = true
			}
		}
	case *wire.ActivityRegularDataNotice:
		for _, row := range m.Info {
			if row == nil || row.ActivityId == 0 {
				continue
			}
			p := s.ActivityPeriod(row.ActivityId)
			p.Started = activityUnixSeconds(row.OpenTime)
			for _, group := range []struct {
				scope string
				rows  []*wire.ActivityRegularAchieve
			}{{"daily", row.DailyAchieve}, {"daily", row.DailyRefreshAchieve}, {"season", row.PoolAchieve}} {
				for _, q := range group.rows {
					if q != nil && q.IsReward {
						scope := group.scope
						// PoolAchieve can also carry a compatibility projection of a
						// received daily task. Its configured scope remains daily;
						// the response array never makes it a permanent season claim.
						if c := gdconf.GetActivityCatalog(); c != nil {
							if r, ok := c.Instances[row.ActivityId]; ok && r.NewActivityType == 4 {
								for _, task := range c.ActivityTasks(r) {
									if task.ID == q.AchieveId && task.Scope == "daily" {
										scope = "daily"
									}
								}
							}
						}
						p.Claims[fmt.Sprintf("%s:%d", ActivityScope(scope, now), q.AchieveId)] = true
					}
				}
			}
		}
	}
}
