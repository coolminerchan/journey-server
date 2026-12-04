package model

import (
	"gucooing/lolo/gdconf"
	"time"
)

// Gate only the extra period supplied by this resource version. Native dates,
// original shop access and purchase history continue to be evaluated normally.
func (s *Player) CanUseReturningRetailGrid(shop, grid uint32, now time.Time) bool {
	key, ok := gdconf.ReturningRetailRow(shop, grid)
	if !ok {
		return !s.FurnitureRetailReady() || !gdconf.IsOtherReturningRetailGrid(shop, grid)
	}
	h := gdconf.GetShopInfo(shop)
	product := gdconf.GetPools(key[2])[key[3]]
	if shopWindow(h.OpeningTime, h.ClosingTime, now) && shopWindow(product.OpeningTime, product.ClosingTime, now) {
		return true
	}
	if !s.FurnitureRetailReady() || now.Before(historicalShopStart) {
		return false
	}
	return !gdconf.HistoricalShopManaged(shop) || gdconf.HistoricalShopOpen(shop)
}
