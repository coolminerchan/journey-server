package gdconf

import (
	"fmt"
	"slices"
	"time"
)

// These are exact, independently selectable local events. There is no
// CreatePayOrder path here. Unknown gift templates keep their former policy.
type journeyGift struct {
	template, shop, tiers, price uint32
}

var journeyGifts = map[uint32]journeyGift{
	3001:      {3001, 10000, 3, 60},
	3002:      {3002, 10001, 7, 120},
	3003:      {3003, 10002, 7, 120},
	3004:      {3004, 10003, 1, 99},
	260212110: {3006, 10005, 7, 120},
	260212111: {3005, 10004, 1, 90},
}

func (c *ActivityCatalog) localGift(r ActivityDefinition) (journeyGift, bool) {
	g, ok := journeyGifts[r.ID]
	if !ok || r.NewActivityType != 2 || r.Template() != g.template {
		return journeyGift{}, false
	}
	cfg := c.Gifts[g.template]
	if cfg.ShopID != g.shop || len(cfg.ActivityGiftItem) != int(g.tiers) {
		return journeyGift{}, false
	}
	for i, q := range cfg.ActivityGiftItem {
		rule := c.AchieveRules[q.AchieveID]
		if rule.NewAchieveCondition != 82 || rule.CountParam != int32(i+1) || len(q.AActivityGiftRewardItem) == 0 {
			return journeyGift{}, false
		}
	}
	return g, true
}

// Bind staged delivery only when the player or host chooses a matching
// activity in the calendar. Never add an event to an existing save on load.
func (c *ActivityCatalog) BindSelectedHistory(p *ActivityPolicy) {
	for _, id := range p.Activities {
		if g, ok := c.localGift(c.Instances[id]); ok && !slices.Contains(p.TieredLoginGifts, g.template) {
			p.TieredLoginGifts = append(p.TieredLoginGifts, g.template)
		}
	}
}

func (c *ActivityCatalog) CalendarSelectable(r ActivityDefinition, p *ActivityPolicy) bool {
	if _, ok := c.localGift(r); ok {
		return c.ResourceProblem(r) == ""
	}
	return c.SupportedByPolicy(r, p)
}

func (c *ActivityCatalog) HistoryLabel(r ActivityDefinition, fallback string) string {
	if g, ok := c.localGift(r); ok {
		return fmt.Sprintf("登录礼包 %d · %d 菱石 · %d 天", g.template, g.price, g.tiers)
	}
	if c.LocalSpendEvent(r) {
		switch r.ID {
		case 4002:
			return "首次菱石直购 · 本地消费"
		case 260326023:
			return "周年庆回馈 · 本地菱石直购累计"
		case 260430022:
			return "五一消费回馈 · 本地菱石直购累计"
		}
	}
	return fallback
}

func (c *ActivityCatalog) CheckLocalGiftPrice(r ActivityDefinition, price int64) bool {
	if _, known := journeyGifts[r.ID]; !known {
		return true
	}
	g, ok := c.localGift(r)
	return ok && int64(g.price) == price
}

// Restrict the local diamond equivalent to the three audited historical
// reward tables. No generic "paid" signal reaches referral, VIP or other tasks.
func (c *ActivityCatalog) LocalSpendEvent(r ActivityDefinition) bool {
	if r.NewActivityType != 4 || r.Template() != r.ID {
		return false
	}
	var pool, first uint32
	var limits []int32
	var kind int32 = 114
	switch r.ID {
	case 4002:
		pool, first, kind, limits = 40023, 80400201, 169, []int32{1}
	case 260326023:
		pool, first, limits = 50903, 80509301, []int32{1000000000, 2900, 8900, 19900, 39900, 79900}
	case 260430022:
		pool, first, limits = 50904, 80509401, []int32{1000000000, 1000, 5000, 20000, 30000}
	default:
		return false
	}
	cfg := c.Regulars[r.ID]
	tasks := c.RegularPools[pool].ActivityRegularPoolItem
	if cfg.PoolID != pool || cfg.DailyPoolID != 0 || cfg.DailyRefreshPoolID != 0 || cfg.RandomPoolID != 0 || len(tasks) != len(limits) {
		return false
	}
	for i, x := range tasks {
		rule := c.AchieveRules[x.AchieveID]
		if x.AchieveID != first+uint32(i) || len(rule.Param) != 0 || rule.NewAchieveCondition != kind || rule.CountParam != limits[i] || len(x.ActivityRegularPoolRewardItem) == 0 {
			return false
		}
	}
	return true
}

func SakuraPassAvailable(c *ActivityCatalog, p *ActivityPolicy, now time.Time) bool {
	if c == nil || p == nil || p.BattlePass != 10000 {
		return false
	}
	r := c.Instances[10000]
	if r.ID != 10000 || r.Template() != 10000 || r.NewActivityType != 3 || !p.AvailableAt(r, now) {
		return false
	}
	a := c.AchieveRules[80200309]
	if a.NewAchieveCondition != 2 || a.CountParam != 20 || len(a.Param) != 1 || a.Param[0] != 6019 {
		return false
	}
	for _, x := range c.PassQuests[c.Passes[10000].SeasonQuestID].BattlePassQuesetItem {
		if x.AchieveID == 80200309 {
			return true
		}
	}
	return false
}
func SakuraPassEnabled(now time.Time) bool {
	return SakuraPassAvailable(GetActivityCatalog(), GetActivityPolicy(), now)
}
