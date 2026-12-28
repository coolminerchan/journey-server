package model

import (
	"fmt"
	"gucooing/lolo/gdconf"
	"time"
)

// The unqualified resource date also exists on older desktop clients.
// Require the Android program when the request uses a split version.
func (s *Player) SetHistoryRetailResource(program, resource string) {
	const mobile = "2026-10-21-14-08-39"
	const data = "2026-11-25-19-55-01"
	s.androidEventRetailReady = (resource == data && program == mobile) ||
		(resource == mobile+"_"+data && (program == mobile || program == ""))
}

func (s *Player) androidHistoryGrid(key [5]uint32, now time.Time) bool {
	if s == nil || !s.androidEventRetailReady {
		return false
	}
	switch key {
	case [5]uint32{400, 42, 444, 1, 6020390}, [5]uint32{400, 90, 492, 1, 6023100}, [5]uint32{400, 108, 478, 1, 6021100}:
	default:
		return false
	}
	x := gdconf.GetPools(key[2])[key[3]]
	if x == nil || len(x.ShopCurrencyItem) != 1 || x.ShopCurrencyItem[0].CurrencyID != 0 || x.ShopCurrencyItem[0].Price != 32800 {
		return false
	}
	c, policy := gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()
	if c == nil || policy == nil || policy.SceneActivity != 260326023 && policy.SceneActivity != 260430022 {
		return false
	}
	r := c.Instances[policy.SceneActivity]
	return c.LocalSpendEvent(r) && policy.AvailableAt(r, now) && c.SupportedByPolicy(r, policy)
}

// Call on the detached player only after an approved store order has
// actually spent diamonds. Its counters are committed alongside the debit.
func (p *Player) RecordHistoricalDiamondOrder(diamonds int64, now time.Time) bool {
	if diamonds <= 0 {
		return false
	}
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return false
	}
	policy := gdconf.GetActivityPolicy()
	r := c.Instances[policy.SceneActivity]
	if !c.LocalSpendEvent(r) || !policy.AvailableAt(r, now) || !c.SupportedByPolicy(r, policy) {
		return false
	}
	p.PrepareActivities(now)
	a := p.ActivityPeriod(r.ID)
	for _, task := range c.ActivityTasks(r) {
		key := fmt.Sprintf("%s:%d", ActivityScope(task.Scope, now), task.ID)
		if c.AchieveRules[task.ID].NewAchieveCondition == 169 {
			a.TaskCounters[key] = 1
		} else {
			// The 1,000,000,000 threshold is a display row, never a prize.
			const limit uint64 = 999999999
			a.TaskCounters[key] = min(limit, min(limit, a.TaskCounters[key])+min(limit, uint64(diamonds))*10)
		}
	}
	p.ActivityDirty = true
	return true
}

// Pass-only mode is restricted to the four recipe offers. The original
// petal rewards require a selected and verified Sakura event.
func sakuraProduct(shop, grid, pool, index, item uint32, now time.Time) bool {
	if !gdconf.SakuraMaterialsEnabled(now) || index != 1 {
		return false
	}
	var want, currency uint32
	var price, count int32
	switch {
	case shop == 19000 && grid >= 1 && grid <= 25 && pool == 19000+grid:
		if !gdconf.SakuraEventEnabled(now) {
			return false
		}
		x := gdconf.GetPools(pool)[index]
		if x == nil || x.ItemID != int32(item) || x.ItemNum <= 0 || x.AddItemID != 0 || len(x.ShopCurrencyItem) != 1 {
			return false
		}
		money := x.ShopCurrencyItem[0]
		if grid == 25 {
			return item == 6020 && x.ItemNum == 1 && money.CurrencyID == 102 && money.Price == 50 && money.IncreasingID == 0
		}
		return money.CurrencyID == 6019 && money.Price > 0
	case shop == 19000 && grid >= 26 && grid <= 28 && pool == 19000+grid:
		want, currency, count, price = 6015+grid-26, 102, 1, 10
		if grid == 27 {
			price = 20
		}
	case shop == 19100 && grid == 1 && pool == 19100:
		want, currency, count, price = 6019, 6018, 2, 1
	default:
		return false
	}
	x := gdconf.GetPools(pool)[index]
	if x == nil || item != want || x.ItemID != int32(want) || x.ItemNum != count || x.AddItemID != 0 || len(x.ShopCurrencyItem) != 1 {
		return false
	}
	money := x.ShopCurrencyItem[0]
	return money.CurrencyID == int32(currency) && money.Price == price && money.IncreasingID == 0
}
