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
			if task.Scope != "daily" && task.Scope != "weekly" {
				if n := s.journeyObjectiveFloor(c.AchieveRules[task.ID]); n > state.TaskCounters[key] {
					state.TaskCounters[key] = n
					s.ActivityDirty = true
					s.SetActiveTime()
				}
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
	// Progress is an absolute fraction in basis points, not a count of pickups.
	if id == 10010 && achieve >= 80200407 && achieve <= 80200409 && scope == "season" {
		if rule := gdconf.GetAchieveConfigure(achieve); rule != nil && rule.NewAchieveCondition == 113 && len(rule.Param) == 1 && rule.Param[0] == 1002 {
			total, _ := s.SceneCompletion(1002)
			return uint64(total)
		}
	}
	state := s.ActivityPeriod(id)
	key := fmt.Sprintf("%s:%d", ActivityScope(scope, now), achieve)
	return state.TaskCounters[key]
}

// journeyObjectiveFloor projects durable player state for non-resetting milestones.
// It must remain side-effect free, including for an imported save.
func (s *Player) journeyObjectiveFloor(r gdconf.ActivityAchieveRule) uint64 {
	var n uint64
	switch r.NewAchieveCondition {
	case 136:
		if len(r.Param) == 1 && r.Param[0] > 0 {
			id := uint32(r.Param[0])
			if q := s.BaseQuestRecord(id); q != nil && q.Status == 3 && !s.QuestSourceAmbiguous(id) {
				return 1
			}
		}
	case 79, 120, 134:
		if s.Character != nil {
			for _, v := range s.Character.CharacterMap {
				if v == nil {
					continue
				}
				if r.NewAchieveCondition == 134 {
					n += uint64(v.BreakLevel)
				} else if len(r.Param) == 1 && r.Param[0] > 0 {
					level := v.Level
					if r.NewAchieveCondition == 120 {
						level = v.Star
					}
					if level >= uint32(r.Param[0]) {
						n++
					}
				}
			}
		}
	case 135:
		if s.Team != nil && s.Team.TeamInfo != nil && s.Character != nil {
			t := s.Team.TeamInfo
			seen := map[uint32]bool{}
			for _, id := range []uint32{t.Char1, t.Char2, t.Char3} {
				if id != 0 && !seen[id] && s.Character.CharacterMap[id] != nil {
					n++
					seen[id] = true
				}
			}
		}
	}
	return n
}

// RecordActivityEvent observes successful server actions, never a claimed client count.
func (s *Player) RecordActivityEvent(condition int32, param uint32, amount uint64) {
	now := time.Now()
	s.RecordRandomTaskEventAt(condition, param, amount, now)
	s.RecordDailyQuestEventAt(condition, param, amount, now)
	s.RecordGlobalAchievementEvent(condition, param, amount)
	s.RecordWorldLevelEvent(condition, param, amount)
	s.RecordNebulaEvent(condition, param, amount)
	s.recordActivityCountersAt(condition, param, amount, now)
}

// Completion events emitted from a daily or wish task must not enter that
// task's progress loop again. Keep the initiating action's period boundary.
func (s *Player) recordActivityCountersAt(condition int32, param uint32, amount uint64, now time.Time) {
	c := gdconf.GetActivityCatalog()
	if c == nil || amount == 0 {
		return
	}
	s.PrepareActivities(now)
	for _, r := range c.ActiveAt(gdconf.GetActivityPolicy(), now) {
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
