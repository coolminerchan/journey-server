package model

import (
	"fmt"
	"gucooing/lolo/gdconf"
	"math"
	"time"
)

var activityZone = time.FixedZone("Asia/Shanghai", 8*3600)

// Activity days refresh at 05:00 Beijing time, including on hosts in UTC.
func ActivityDay(now time.Time) string {
	return now.In(activityZone).Add(-5 * time.Hour).Format("2006-01-02")
}
func ActivityWeek(now time.Time) string {
	t := now.In(activityZone).Add(-5 * time.Hour)
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format("2006-01-02")
}

func ActivityOpenDay(p *ActivityPeriod, now time.Time) uint32 {
	if p == nil || p.Started <= 0 {
		return 1
	}
	start, _ := time.ParseInLocation("2006-01-02", ActivityDay(time.Unix(p.Started, 0)), activityZone)
	today, _ := time.ParseInLocation("2006-01-02", ActivityDay(now), activityZone)
	days := today.Sub(start) / (24 * time.Hour)
	if days < 0 {
		return 1
	}
	return uint32(min(int64(days)+1, int64(math.MaxUint32)))
}
func ActivityScope(scope string, now time.Time) string {
	switch scope {
	case "daily":
		return "d" + ActivityDay(now)
	case "weekly":
		return "w" + ActivityWeek(now)
	default:
		return "season"
	}
}
func (s *Player) PrepareActivities(now time.Time) {
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return
	}
	policy := gdconf.GetActivityPolicy()
	for _, r := range c.ActiveAt(policy, now) {
		state := s.preparePassSeason(r, policy)
		if state.Started == 0 {
			state.Started = now.Unix()
		}
		for _, task := range c.ActivityTasks(r) {
			key := fmt.Sprintf("%s:%d", ActivityScope(task.Scope, now), task.ID)
			if _, exists := state.TaskCounters[key]; !exists {
				state.TaskCounters[key] = 0
			}
		}
		if state.LastLoginDay != ActivityDay(now) {
			state.LastLoginDay = ActivityDay(now)
			if state.LoginDays < math.MaxUint32 {
				state.LoginDays++
			}
			seen := map[string]bool{}
			for _, task := range c.ActivityTasks(r) {
				rule := gdconf.GetAchieveConfigure(task.ID)
				if rule == nil || rule.NewAchieveCondition != 82 {
					continue
				}
				key := fmt.Sprintf("%s:%d", ActivityScope(task.Scope, now), task.ID)
				if seen[key] {
					continue
				}
				seen[key] = true
				if state.TaskCounters[key] < math.MaxUint64 {
					state.TaskCounters[key]++
				}
				s.ActivityDirty = true
				s.SetActiveTime()
			}
		}
		if state.Week != ActivityWeek(now) {
			state.Week = ActivityWeek(now)
			state.WeekExp = 0
		}
	}
}
func (s *Player) ActivityCount(id, achieve uint32, scope string, now time.Time) uint64 {
	state := s.ActivityPeriod(id)
	key := fmt.Sprintf("%s:%d", ActivityScope(scope, now), achieve)
	return state.TaskCounters[key]
}

// RecordActivityEvent observes successful server actions, never a claimed client count.
func (s *Player) RecordActivityEvent(condition int32, param uint32, amount uint64) {
	s.RecordRandomTaskEventAt(condition, param, amount, time.Now())
	s.RecordDailyQuestEventAt(condition, param, amount, time.Now())
	s.RecordGlobalAchievementEvent(condition, param, amount)
	s.RecordWorldLevelEvent(condition, param, amount)
	s.RecordNebulaEvent(condition, param, amount)
	c := gdconf.GetActivityCatalog()
	if c == nil || amount == 0 {
		return
	}
	now := time.Now()
	s.PrepareActivities(now)
	for _, r := range c.Active(gdconf.GetActivityPolicy()) {
		seen := map[string]bool{}
		for _, task := range c.ActivityTasks(r) {
			rule := gdconf.GetAchieveConfigure(task.ID)
			if rule == nil || rule.NewAchieveCondition != condition {
				continue
			}
			if len(rule.Param) > 0 {
				matched := false
				for _, v := range rule.Param {
					if uint32(v) == param {
						matched = true
					}
				}
				if !matched {
					continue
				}
			}
			key := fmt.Sprintf("%s:%d", ActivityScope(task.Scope, now), task.ID)
			if seen[key] {
				continue
			}
			seen[key] = true
			state := s.ActivityPeriod(r.ID)
			old := state.TaskCounters[key]
			if old > math.MaxUint64-amount {
				state.TaskCounters[key] = math.MaxUint64
			} else {
				state.TaskCounters[key] = old + amount
			}
			s.ActivityDirty = true
			s.SetActiveTime()
		}
	}
}
func (s *Player) RecordActivityCosts(costs map[uint32]int64) {
	for id, n := range costs {
		if n <= 0 {
			continue
		}
		switch id {
		case 10:
			s.RecordActivityEvent(80, 0, uint64(n))
		case 11:
			s.RecordActivityEvent(81, 0, uint64(n))
		case 101:
			s.RecordActivityEvent(85, 0, uint64(n))
		}
	}
}
func (s *Player) ActivityLogin(now time.Time) {
	s.PrepareActivities(now)
	s.ActivityState().LastLoginDay = ActivityDay(now)
}
