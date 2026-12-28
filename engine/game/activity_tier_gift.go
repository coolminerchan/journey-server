package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

func activeGiftShop(shop uint32, now time.Time) (gdconf.ActivityDefinition, bool) {
	catalog := gdconf.GetActivityCatalog()
	if catalog == nil {
		return gdconf.ActivityDefinition{}, false
	}
	policy := gdconf.GetActivityPolicy()
	for _, r := range catalog.ActiveAt(policy, now) {
		if r.NewActivityType == 2 && slices.Contains(policy.TieredLoginGifts, r.Template()) && catalog.Gifts[r.Template()].ShopID == shop {
			return r, true
		}
	}
	return gdconf.ActivityDefinition{}, false
}

// The earlier immediate-delivery purchase is evidence for all tiers. Reading
// it never creates another entitlement; only a new purchase can enter staged mode.
func giftEntitlement(s *model.Player, r gdconf.ActivityDefinition, shop uint32, now time.Time) (purchased, full bool) {
	period := s.ActivityPeriod(r.ID)
	if period.GiftStaged {
		return true, false
	}
	if period.HasBuy {
		return true, true
	}
	grid := s.ShopGridState(shop, 1, now)
	if grid != nil && (grid.LifetimeTimes > 0 || grid.BuyTimes > 0) {
		return true, true
	}
	return false, false
}

func buyTieredGift(s *model.Player, r gdconf.ActivityDefinition, req *proto.ShopBuyReq, now time.Time) ([]*proto.ItemDetail, proto.StatusCode) {
	cfg := gdconf.GetGrid(req.ShopId, req.GridId)
	if req.BuyTimes != 1 || req.ItemId != 0 || req.GridId != 1 || cfg == nil || cfg.BuyMaxCount != 1 {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	pool := gdconf.GetPools(uint32(cfg.ShopPoolID))
	if len(pool) != 1 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	var price int64
	for _, row := range pool {
		if row.ItemID != 0 || row.ItemNum != 0 || row.AddItemID != 0 || len(row.ShopCurrencyItem) != 1 {
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		fee := row.ShopCurrencyItem[0]
		if fee.CurrencyID != 0 || fee.Price <= 0 || fee.Price%10 != 0 || fee.IncreasingID != 0 {
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		price = int64(fee.Price) / 10
	}
	if !gdconf.GetActivityCatalog().CheckLocalGiftPrice(r, price) {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	_, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if has, _ := giftEntitlement(p, r, req.ShopId, now); has {
			return nil, nil, proto.StatusCode_StatusCode_ShopGridBuyNumLimit
		}
		return p.ActivityTransaction(map[uint32]int64{108: price}, nil, func(next *model.Player) proto.StatusCode {
			state := next.ShopGridState(req.ShopId, req.GridId, now)
			state.BuyTimes++
			state.LifetimeTimes++
			edition := next.ActivityPeriod(r.ID)
			edition.GiftStaged = true
			edition.HasBuy = true
			next.RecordHistoricalDiamondOrder(price, now)
			return 1
		})
	})
	return changed, status
}
