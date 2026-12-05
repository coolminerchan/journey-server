package model

import (
	"fmt"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"math"
	"strconv"
	"time"
)

func GiftGlobalLimit(key string, fallback uint32) uint32 {
	if row := gdconf.GetGlobalConfigConfigure(key); row != nil && len(row.Values) == 1 {
		if n, e := strconv.ParseUint(row.Values[0], 10, 32); e == nil {
			return uint32(n)
		}
	}
	return fallback
}
func giftWeek(now time.Time) string {
	year, week := now.In(time.FixedZone("CST", 8*3600)).ISOWeek()
	return fmt.Sprintf("%04d-%02d", year, week)
}
func (s *Player) WeekGiftCount(now time.Time) uint32 { return s.GiftWeeks[giftWeek(now)] }

func (s *Player) GiftOffer(shop, grid, pool uint32, now time.Time) (*excel.ShopPoolConfigureItem, bool) {
	cfg := gdconf.GetGrid(shop, grid)
	if cfg == nil || !cfg.IsGift || !s.CanUseShop(shop, now) || !s.shopGridUnlocked(shop, cfg, now) {
		return nil, false
	}
	state := s.ShopGridState(shop, grid, now)
	if state == nil || state.PoolID != pool || state.Period == "unsupported" || cfg.BuyMaxCount >= 0 && state.BuyTimes >= uint32(cfg.BuyMaxCount) {
		return nil, false
	}
	var selected *excel.ShopPoolConfigureItem
	for _, row := range gdconf.GetPools(pool) {
		if row.ItemID <= 0 || row.ItemNum <= 0 || row.ItemNum > 1000 || !shopOfferAvailable(shop, grid, pool, row, now) || int32(s.shopLevel()) < row.MinLevel || row.MaxLevel > 0 && int32(s.shopLevel()) > row.MaxLevel {
			continue
		}
		if uint32(row.Index) == state.PoolIndex {
			selected = row
			break
		}
		if selected == nil || row.Index < selected.Index {
			selected = row
		}
	}
	if selected == nil {
		return nil, false
	}
	item := gdconf.GetItemConfigure(uint32(selected.ItemID))
	if item == nil {
		return nil, false
	}
	switch proto.EBagItemTag(item.NewBagItemTag) {
	case proto.EBagItemTag_EBagItemTag_Gift, proto.EBagItemTag_EBagItemTag_Fashion, proto.EBagItemTag_EBagItemTag_Head, proto.EBagItemTag_EBagItemTag_Furniture, proto.EBagItemTag_EBagItemTag_Umbrella, proto.EBagItemTag_EBagItemTag_WallPaper, proto.EBagItemTag_EBagItemTag_Pendant, proto.EBagItemTag_EBagItemTag_AvatarFrame, proto.EBagItemTag_EBagItemTag_PhoneCase:
	default:
		return nil, false
	}
	if !selected.IsRepeatedInBag && s.OwnsShopItem(uint32(selected.ItemID)) {
		return nil, false
	}
	return selected, true
}

// The original confirmed gift UI sends WishListBuy for positive currency IDs.
// Existing cash-table adaptation therefore keeps gifts on local item currency,
// without creating or pretending to complete publisher payment orders.
func (s *Player) GiftShopTo(other *Player, shop, grid, pool uint32, now time.Time) (senderChanged, recipientItems, recipientChanged []*proto.ItemDetail, status proto.StatusCode) {
	if !s.CanUseFurnitureRetailGrid(shop, grid) || !s.CanUseReturningRetailGrid(shop, grid, now) {
		return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	status = s.AtomicPlayerPair(other, func(p, receiver *Player) proto.StatusCode {
		if !p.CanUseShop(shop, now) || p.WeekGiftCount(now) >= GiftGlobalLimit("CommodityGiftLimitNumber", 3) {
			return proto.StatusCode_StatusCode_BadReq
		}
		offer, ok := receiver.GiftOffer(shop, grid, pool, now)
		if !ok {
			return proto.StatusCode_StatusCode_BadReq
		}
		costs := map[uint32]int64{}
		for _, currency := range offer.ShopCurrencyItem {
			if currency.CurrencyID < 0 || currency.Price < 0 || currency.IncreasingID != 0 {
				return proto.StatusCode_StatusCode_CfgNotFound
			}
			item, price := uint32(currency.CurrencyID), int64(currency.Price)
			if currency.WishlistPrice > 0 {
				price = int64(currency.WishlistPrice)
			}
			if item == 0 {
				if currency.WishlistPrice > 0 && currency.WishlistPrice != currency.Price {
					return proto.StatusCode_StatusCode_CfgNotFound
				}
				var allowed bool
				price, allowed = gdconf.CashShopPrice(shop, grid, pool, uint32(offer.Index), uint32(offer.ItemID), int64(currency.Price))
				if !allowed {
					return proto.StatusCode_StatusCode_CfgNotFound
				}
				item = 108
			}
			if item == 0 || price <= 0 || price > math.MaxInt64-costs[item] {
				return proto.StatusCode_StatusCode_CfgNotFound
			}
			costs[item] += price
		}
		if len(costs) == 0 {
			return proto.StatusCode_StatusCode_CfgNotFound
		}
		var code proto.StatusCode
		_, senderChanged, code = p.ActivityTransaction(costs, nil, nil)
		if code != 1 {
			return code
		}
		itemID := uint32(offer.ItemID)
		def := gdconf.GetItemConfigure(itemID)
		if def.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Gift) {
			if receiver.CheckGiftBag(itemID) != nil {
				return proto.StatusCode_StatusCode_CfgNotFound
			}
			openings, c := receiver.purchasedGiftOpenings(itemID, uint32(offer.ItemNum))
			if c != 1 {
				return c
			}
			for _, opening := range openings {
				for _, reward := range opening.rewards {
					if row := gdconf.GetItemConfigure(reward.ItemID); row != nil && (row.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Fashion) || row.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Head)) && receiver.OwnsShopItem(reward.ItemID) {
						return proto.StatusCode_StatusCode_ShopItemAlreadyInBag
					}
				}
				items, changed, c := receiver.giftGrant(opening.giftID, nil, opening.rewards)
				if c != 1 {
					return c
				}
				recipientItems = append(recipientItems, items...)
				recipientChanged = append(recipientChanged, changed...)
			}
		} else {
			recipientItems, recipientChanged, code = receiver.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: itemID, ItemNum: int64(offer.ItemNum)}}, nil)
			if code != 1 {
				return code
			}
		}
		if offer.AddItemID > 0 && offer.AddItemNum > 0 {
			row := gdconf.GetItemConfigure(uint32(offer.AddItemID))
			if row == nil {
				return proto.StatusCode_StatusCode_CfgNotFound
			}
			items, changed, c := receiver.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: uint32(offer.AddItemID), ItemNum: int64(offer.AddItemNum)}}, nil)
			if c != 1 {
				return c
			}
			recipientItems = append(recipientItems, items...)
			recipientChanged = append(recipientChanged, changed...)
		}
		state := receiver.ShopGridState(shop, grid, now)
		if state.BuyTimes == math.MaxUint32 || state.LifetimeTimes == math.MaxUint32 {
			return proto.StatusCode_StatusCode_SysErr
		}
		state.BuyTimes++
		state.LifetimeTimes++
		state.PoolIndex = uint32(offer.Index)
		if p.GiftWeeks == nil {
			p.GiftWeeks = map[string]uint32{}
		}
		p.GiftWeeks[giftWeek(now)]++
		out := receiver.WishList[:0]
		for _, wish := range receiver.WishList {
			if wish == nil || wish.ShopId != shop || wish.GridId != grid {
				out = append(out, wish)
			}
		}
		receiver.WishList = out
		return proto.StatusCode_StatusCode_Ok
	})
	if status != 1 {
		return nil, nil, nil, status
	}
	return senderChanged, recipientItems, recipientChanged, status
}
