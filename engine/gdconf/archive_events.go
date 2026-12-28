package gdconf

import "time"

// The old promotion stores a short quest ID. The preserved banner records
// have full IDs. Prefer the exact rerun only inside its own equivalence group
// and only when the corresponding promotion is selected.
type rerunLink struct{ promotion, character, icon int32 }

var linkedEditions = map[int32]rerunLink{
	103015: {5080, 301004, 3004},
	103017: {26010830, 302003, 3006},
	103018: {26012930, 101004, 3007},
	203020: {260311030, 401004, 3020},
}

func linkedEdition(c *ActivityCatalog, p *ActivityPolicy, pool *GachaData, now time.Time) bool {
	if c == nil || p == nil || pool == nil || pool.Conf == nil {
		return false
	}
	x := pool.Conf
	link, ok := linkedEditions[x.ID]
	if !ok || x.CharacterID1 != link.character || x.IconID != link.icon || x.NewUIGachaType != 3 {
		return false
	}
	r := c.Instances[uint32(link.promotion)]
	return r.NewActivityType == 5 && c.archivePanel(r) && p.AvailableAt(r, now) && r.OpeningTime == x.OpeningTime && r.ClosingTime == x.ClosingTime
}

// The two sakura dates share the original task layout but not claim state.
// Do not enable the shared panel if an unrelated/partial template is present.
func (c *ActivityCatalog) sakuraEntry(r ActivityDefinition) bool {
	if c == nil || (r.ID != 4001 && r.ID != 5082) || r.NewActivityType != 4 || r.ActivityID != r.ID || r.IconID != r.ID || r.TextID != r.ID {
		return false
	}
	cfg := c.Regulars[r.ID]
	root := r.ID * 10
	if cfg.ID != r.ID || cfg.DailyPoolID != root+1 || cfg.DailyRefreshPoolID != 0 || cfg.RandomPoolID != root+2 || cfg.PoolID != root+3 {
		return false
	}
	base := 80000000 + r.ID*100
	daily := c.RegularPools[cfg.DailyPoolID].ActivityRegularPoolItem
	stages := c.RegularPools[cfg.PoolID].ActivityRegularPoolItem
	tasks := c.RegularPools[cfg.RandomPoolID].ActivityRegularPoolItem
	if len(daily) != 1 || len(tasks) != 14 || len(stages) != 10 {
		return false
	}
	one := func(t RegularQuest, id uint32, n int64) bool {
		awards := t.ActivityRegularPoolRewardItem
		return t.Days == 0 && len(awards) == 1 && awards[0].ItemID == id && awards[0].ItemNum == n
	}
	login := c.AchieveRules[daily[0].AchieveID]
	if daily[0].AchieveID != base+1 || login.NewAchieveCondition != 82 || login.CountParam != 1 || !one(daily[0], 6020, 3) {
		return false
	}
	conditions := [...]int32{86, 75, 76, 74, 61, 62, 63, 64, 26, 46, 80, 51, 22, 165}
	for i, t := range tasks {
		a := c.AchieveRules[t.AchieveID]
		if t.AchieveID != base+11+uint32(i) || a.NewAchieveCondition != conditions[i] || a.CountParam <= 0 || len(t.ActivityRegularPoolRewardItem) != 1 {
			return false
		}
		item := t.ActivityRegularPoolRewardItem[0]
		if item.ItemID < 6015 || item.ItemID > 6017 || item.ItemNum <= 0 {
			return false
		}
	}
	for i, t := range stages {
		a := c.AchieveRules[t.AchieveID]
		if t.AchieveID != base+51+uint32(i) || a.NewAchieveCondition != 2 || a.CountParam != 10*int32(i+1) || len(a.Param) != 1 || a.Param[0] != 6019 || !one(t, 102, 30) {
			return false
		}
	}
	return true
}

func SakuraEventEnabled(now time.Time) bool {
	c := GetActivityCatalog()
	if c == nil {
		return false
	}
	p := GetActivityPolicy()
	if p == nil || (p.SceneActivity != 4001 && p.SceneActivity != 5082) {
		return false
	}
	r := c.Instances[p.SceneActivity]
	return p.AvailableAt(r, now) && c.sakuraEntry(r)
}

func SakuraMaterialsEnabled(now time.Time) bool {
	return SakuraEventEnabled(now) || SakuraPassEnabled(now)
}

// The missing 7024 art is replaced by actual items in the pool. Do not
// advertise those items or enable the archive if the source no longer matches.
func (c *ActivityCatalog) zongyiEntry(r ActivityDefinition) bool {
	if r.ID != 260514013 || r.ActivityID != 7024 || r.IconID != 260514013 || r.NewActivityType != 6 {
		return false
	}
	cfg := c.Turntables[7024]
	if cfg.ID != 7024 || cfg.TurntablePoolID != 70241 || cfg.CostItemID != 126 || cfg.FirstOneNeedItemNum != 6 || cfg.OneNeedItemNum != 1 || cfg.NewTurntableType != 1 {
		return false
	}
	slots := c.TurntablePools[70241].TurntablePoolItem
	if len(slots) != 13 {
		return false
	}
	prizes := [...]uint32{4201042, 4201043, 4404, 7012, 1502, 102, 401, 104, 125, 125, 101, 101, 110}
	weights := [...]int64{30, 30, 30, 30, 160, 100, 200, 140, 100, 100, 200, 200, 30}
	limits := [...]int32{1, 1, 1, 1, 8, 5, 8, 2, 1, 1, 1, 1, 1}
	amounts := [...]int64{1, 1, 1, 1, 1, 60, 1, 1, 2, 5, 10000, 20000, 1}
	for i, t := range slots {
		if t.Index != uint32(i+1) || t.ItemID != prizes[i] || t.ItemNum != amounts[i] || t.LimitNum != limits[i] || t.Weight != weights[i] || t.IsSpecial != (i < 3) {
			return false
		}
	}
	return true
}
