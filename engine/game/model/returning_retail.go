package model

import (
	"gucooing/lolo/gdconf"
	"time"
)

// Gate only the extra period supplied by this resource version. Native dates,
// original shop access and purchase history continue to be evaluated normally.
func (s *Player) CanUseReturningRetailGrid(shop, grid uint32, now time.Time) bool {
	key, ok := gdconf.ReturningRetailRow(shop, grid)
	// These three Android client rows have no embedded dates. Require the
	// matching v6 promotion even if the old retail calendar would be open.
	if s != nil && s.androidEventRetailReady && shop == 900 && grid == 62 && !now.Before(historicalShopStart) {
		// Expired launch-only listing for the same chair, not its returning price.
		return false
	}
	if s != nil && s.androidEventRetailReady && shop == 900 && (grid == 52 || grid == 61 || grid == 75) {
		return ok && key[0] == shop && key[1] == grid && s.selectedMobilePromotion(key, now)
	}
	if !ok {
		if shop == 400 && grid == 76 && gdconf.IsOtherReturningRetailGrid(shop, grid) && s.androidHistoryGrid([5]uint32{400, 108, 478, 1, 6021100}, now) {
			return false
		}
		return !s.FurnitureRetailReady() || !gdconf.IsOtherReturningRetailGrid(shop, grid)
	}
	h := gdconf.GetShopInfo(shop)
	product := gdconf.GetPools(key[2])[key[3]]
	if shopWindow(h.OpeningTime, h.ClosingTime, now) && shopWindow(product.OpeningTime, product.ClosingTime, now) {
		return true
	}
	if now.Before(historicalShopStart) || (!s.FurnitureRetailReady() && !s.androidHistoryGrid(key, now)) {
		return false
	}
	return !gdconf.HistoricalShopManaged(shop) || gdconf.HistoricalShopOpen(shop)
}

// Keep the desktop returning catalog and unrelated Android grids unchanged.
// A promotion authorizes only the canonical product, never a price override.
func (s *Player) selectedMobilePromotion(key [5]uint32, now time.Time) bool {
	if s == nil || !s.androidEventRetailReady || now.Before(historicalShopStart) {
		return false
	}
	var activity uint32
	var price int32
	switch key {
	case [5]uint32{900, 52, 951, 1, 6027040}:
		activity, price = 26010860, 980
	case [5]uint32{900, 61, 960, 1, 4644031}:
		activity, price = 260311061, 380
	case [5]uint32{900, 75, 974, 1, 5043915}:
		activity, price = 260311060, 2000
	default:
		return false
	}
	c, p := gdconf.GetActivityCatalog(), gdconf.GetActivityPolicy()
	if c == nil || p == nil || gdconf.HistoricalShopManaged(key[0]) && !gdconf.HistoricalShopOpen(key[0]) {
		return false
	}
	r := c.Instances[activity]
	if r.ID != activity || r.NewActivityType != 5 || r.ActivityID != 4 || r.IconID != activity || r.TextID != activity ||
		r.QuestID != 0 || r.DialogID != 0 || !p.AvailableAt(r, now) || !c.SupportedByPolicy(r, p) {
		return false
	}
	grid := gdconf.GetGrid(key[0], key[1])
	if grid == nil || grid.FirstBuyShopPoolID != 0 || grid.ShopPoolID != int32(key[2]) || grid.BuyMaxCount != 1 {
		return false
	}
	x := gdconf.GetPools(key[2])[key[3]]
	if x == nil || x.Index != int32(key[3]) || x.ItemID != int32(key[4]) || x.ItemNum != 1 || x.AddItemID != 0 || len(x.ShopCurrencyItem) != 1 {
		return false
	}
	cost := x.ShopCurrencyItem[0]
	return cost != nil && cost.CurrencyID == 108 && cost.Price == price && cost.IncreasingID == 0
}
