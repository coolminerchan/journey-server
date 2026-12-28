package model

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"math"
	"strconv"
	"strings"
	"time"
)

func shopWindow(open, close string, now time.Time) bool {
	loc := time.FixedZone("Game", 8*3600)
	for i, text := range []string{open, close} {
		if text == "" {
			continue
		}
		v, e := time.ParseInLocation("2006-01-02 15:04:05", text, loc)
		if e != nil || i == 0 && now.Before(v) || i == 1 && now.After(v) {
			return false
		}
	}
	return true
}

var historicalShopStart = time.Date(2026, 12, 2, 0, 0, 0, 0, time.FixedZone("Game", 8*3600))

func shopOfferAvailable(shop, grid, pool uint32, item *excel.ShopPoolConfigureItem, now time.Time) bool {
	header := gdconf.GetShopInfo(shop)
	if header == nil || item == nil {
		return false
	}
	if (shop == 19000 || shop == 19100) && !shopWindow(header.OpeningTime, header.ClosingTime, now) {
		return shopWindow(item.OpeningTime, item.ClosingTime, now) && sakuraProduct(shop, grid, pool, uint32(item.Index), uint32(item.ItemID), now)
	}
	returning := !now.Before(historicalShopStart) && gdconf.ReturningRetailOffer(shop, grid, pool, uint32(item.Index), uint32(item.ItemID))
	if !returning && !shopWindow(item.OpeningTime, item.ClosingTime, now) {
		return false
	}
	if gdconf.HistoricalShopOpen(shop) && !shopWindow(header.OpeningTime, header.ClosingTime, now) {
		return returning || !now.Before(historicalShopStart) && gdconf.HistoricalShopOffer(shop, grid, pool, uint32(item.Index), uint32(item.ItemID))
	}
	return true
}

// A shop reopened after its event ends can expose only supported entries from
// the original pool. The historical ledger remains intact for every grid.
func HistoricalShopGridVisible(shop, grid uint32, state *GridInfo, now time.Time) bool {
	if shop == 19000 || shop == 19100 {
		if state == nil {
			return false
		}
		return shopOfferAvailable(shop, grid, state.PoolID, gdconf.GetPools(state.PoolID)[state.PoolIndex], now)
	}
	if !gdconf.HistoricalShopOpen(shop) {
		return true
	}
	header := gdconf.GetShopInfo(shop)
	if header == nil || state == nil {
		return false
	}
	if shopWindow(header.OpeningTime, header.ClosingTime, now) {
		return true
	}
	item := gdconf.GetPools(state.PoolID)[state.PoolIndex]
	return shopOfferAvailable(shop, grid, state.PoolID, item, now)
}
func shopPeriod(cfg *excel.ShopGridConfigureItem, now time.Time) (string, int64) {
	if cfg.NewShopRefreshType == 0 {
		return "permanent", 0
	}
	n := now.In(historicalShopStart.Location())
	start := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, n.Location())
	var next time.Time
	switch cfg.NewShopRefreshType {
	case 1:
		if len(cfg.RefreshTime) == 0 || cfg.RefreshTime[0] <= 0 {
			return "unsupported", 0
		}
		span := int64(cfg.RefreshTime[0])
		return fmt.Sprint(now.Unix() / span), (now.Unix()/span + 1) * span * 1000
	case 2:
		next = start.AddDate(0, 0, 1)
	case 3:
		start = start.AddDate(0, 0, -(int(n.Weekday())+6)%7)
		next = start.AddDate(0, 0, 7)
	case 4:
		start = time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, n.Location())
		next = start.AddDate(0, 1, 0)
	default:
		return "unsupported", 0
	}
	return fmt.Sprint(start.Unix()), next.UnixMilli()
}
func (s *Player) shopLevel() uint32 {
	if s.GameplayLevel != nil {
		return s.GameplayLevel.Level
	}
	if b, ok := db.GetGameBasic(s.UserId); ok {
		return b.Level
	}
	return 1
}
func (s *Player) ShopGridState(shop, grid uint32, now time.Time) *GridInfo {
	return s.shopGridState(shop, grid, now, s.observedShopPurchases(shop)[grid])
}

func (s *Player) VisibleShopGrids(shop uint32, ids []uint32, now time.Time) []*proto.ShopGrid {
	grids := make([]*proto.ShopGrid, 0, len(ids))
	if len(ids) == 0 {
		return grids
	}
	purchases := s.observedShopPurchases(shop)
	for _, id := range ids {
		cfg := gdconf.GetGrid(shop, id)
		if cfg == nil {
			continue
		}
		state := GridInfo{ShopID: shop, GridID: id}
		if s.Shop != nil {
			if prior := s.Shop.ShopInfos[shop]; prior != nil {
				if row := prior.ShopGrids[id]; row != nil {
					state = *row
				}
			}
		}
		resolveShopGrid(&state, cfg, now, purchases[id])
		if HistoricalShopGridVisible(shop, id, &state, now) {
			grids = append(grids, state.ShopGrid())
		}
	}
	return grids
}

func (s *Player) shopGridState(shop, grid uint32, now time.Time, purchases []*proto.ShopGrid) *GridInfo {
	cfg := gdconf.GetGrid(shop, grid)
	if cfg == nil {
		return nil
	}
	v := s.GetShopModel().GetShopInfo(shop).GetGridInfo(grid)
	resolveShopGrid(v, cfg, now, purchases)
	return v
}
func resolveShopGrid(v *GridInfo, cfg *excel.ShopGridConfigureItem, now time.Time, purchases []*proto.ShopGrid) {
	period, next := shopPeriod(cfg, now)
	if v.Period == "" {
		v.LifetimeTimes = max(v.LifetimeTimes, v.BuyTimes)
		v.Period = period
	} else if v.Period != period {
		v.BuyTimes = 0
		v.Period = period
	}
	v.UpdateTime = next
	mergeObservedShopGrid(purchases, uint32(cfg.ShopPoolID), uint32(cfg.FirstBuyShopPoolID), period, next, v)
	v.PoolID = uint32(cfg.ShopPoolID)
	if v.LifetimeTimes == 0 && cfg.FirstBuyShopPoolID > 0 {
		v.PoolID = uint32(cfg.FirstBuyShopPoolID)
	}
	var best uint32
	found := false
	for id := range gdconf.GetPools(v.PoolID) {
		if !found || id < best {
			best = id
			found = true
		}
	}
	if found {
		v.PoolIndex = best
	}
}
func (s *Player) CanUseShop(shop uint32, now time.Time) bool {
	row := gdconf.GetShopInfo(shop)
	if gdconf.HistoricalShopManaged(shop) && !gdconf.HistoricalShopOpen(shop) {
		return false
	}
	// The selected Hotpot family contains both the event store and the pot
	// exchange. Their original prices and item bindings remain table-driven.
	reopened := (shop == 19000 || shop == 19100) && gdconf.SakuraMaterialsEnabled(now) ||
		(shop == 19300 || shop == 19400) && gdconf.HotpotMaterialsEnabled() ||
		!now.Before(historicalShopStart) && gdconf.HistoricalShopOpen(shop)
	if row == nil || !reopened && !shopWindow(row.OpeningTime, row.ClosingTime, now) {
		return false
	}
	if row.UnlockItemID > 0 {
		if v := s.GetItemModel().GetItemBaseInfo(uint32(row.UnlockItemID)); v == nil || v.Num <= 0 {
			return false
		}
	}
	return true
}
func (s *Player) shopGridUnlocked(shop uint32, cfg *excel.ShopGridConfigureItem, now time.Time) bool {
	if cfg.NewGridConditionType == 0 {
		return true
	}
	raw := strings.FieldsFunc(cfg.ConditionParam, func(r rune) bool { return r == ',' || r == ':' || r == '|' || r == ';' })
	if len(raw) == 0 {
		return false
	}
	for _, part := range raw {
		id, e := strconv.ParseUint(part, 10, 32)
		if e != nil {
			return false
		}
		v := s.ShopGridState(shop, uint32(id), now)
		if v == nil {
			return false
		}
		prior := gdconf.GetGrid(shop, uint32(id))
		if cfg.NewGridConditionType == 1 {
			if prior.BuyMaxCount <= 0 || v.BuyTimes < uint32(prior.BuyMaxCount) {
				return false
			}
		} else if cfg.NewGridConditionType == 2 {
			if v.LifetimeTimes == 0 && v.BuyTimes == 0 {
				return false
			}
		} else {
			return false
		}
	}
	return true
}
func (s *Player) BuyShop(shop, grid, item, times uint32, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if !s.CanUseFurnitureRetailGrid(shop, grid) || !s.CanUseReturningRetailGrid(shop, grid, now) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	cfg := gdconf.GetGrid(shop, grid)
	if cfg == nil || times == 0 || times > 1000 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	// Evaluate refresh on a detached quote so invalid purchases do not mutate state.
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	quote := &Player{UserId: s.UserId}
	if json.Unmarshal(raw, quote) != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	if !quote.CanUseShop(shop, now) || !quote.shopGridUnlocked(shop, cfg, now) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	state := quote.ShopGridState(shop, grid, now)
	if state.Period == "unsupported" || uint64(state.BuyTimes)+uint64(times) > math.MaxUint32 || uint64(state.LifetimeTimes)+uint64(times) > math.MaxUint32 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if cfg.BuyMaxCount >= 0 && uint64(state.BuyTimes)+uint64(times) > uint64(cfg.BuyMaxCount) {
		return nil, nil, proto.StatusCode_StatusCode_ShopGridBuyNumLimit
	}
	var choice *excel.ShopPoolConfigureItem
	for _, row := range gdconf.GetPools(state.PoolID) {
		if row.ItemID == int32(item) && shopOfferAvailable(shop, grid, state.PoolID, row, now) && int32(s.shopLevel()) >= row.MinLevel && (row.MaxLevel == 0 || int32(s.shopLevel()) <= row.MaxLevel) {
			if choice == nil || row.Index < choice.Index {
				choice = row
			}
		}
	}
	if choice == nil || choice.ItemNum <= 0 && gdconf.GetShopInfo(shop).NewShopType != 7 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if !choice.IsRepeatedInBag && times > 1 {
		return nil, nil, proto.StatusCode_StatusCode_ShopSingleBuyNumLimit
	}
	if !choice.IsRepeatedInBag && quote.OwnsShopItem(item) {
		return nil, nil, proto.StatusCode_StatusCode_ShopItemAlreadyInBag
	}
	var giftID uint32
	var giftOpenings []purchasedGiftOpening
	if product := gdconf.GetItemConfigure(item); product != nil && product.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Gift) {
		if quote.CheckGiftBag(item) != nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		definition := gdconf.GetGiftBag(uint32(product.RelateID))
		if definition == nil || definition.Rule.Mode == "choice" {
			// ShopBuy has no selected-item field. Never choose on the player's
			// behalf, nor charge a purchase that cannot settle its contents.
			return nil, nil, proto.StatusCode_StatusCode_ModuleClose
		}
		quantity := int64(choice.ItemNum) * int64(times)
		if quantity <= 0 || quantity > math.MaxUint32 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		var status proto.StatusCode
		giftID = uint32(product.RelateID)
		giftOpenings, status = quote.purchasedGiftOpenings(item, uint32(quantity))
		if status != proto.StatusCode_StatusCode_Ok {
			return nil, nil, status
		}
	}
	var characterPass uint32
	if row := gdconf.GetShopInfo(shop); row != nil && row.NewShopType == 7 {
		target := gdconf.GetCharacterInfoByShop(shop)
		if target == nil || times != 1 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		characterPass = uint32(target.ID)
		character := quote.GetCharacterModel().GetCharacterInfo(characterPass)
		if character == nil {
			return nil, nil, proto.StatusCode_StatusCode_CharacterPlaced
		}
		if character.IsUnlockPayment {
			return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
		}
	}
	costs := map[uint32]int64{}
	for _, currency := range choice.ShopCurrencyItem {
		currencyID := uint32(currency.CurrencyID)
		configuredPrice := int64(currency.Price)
		if currency.CurrencyID == 0 && currency.Price > 0 {
			var ok bool
			configuredPrice, ok = gdconf.CashShopPrice(shop, grid, state.PoolID, uint32(choice.Index), item, int64(currency.Price))
			if !ok || currency.IncreasingID != 0 || len(choice.ShopCurrencyItem) != 1 {
				return nil, nil, proto.StatusCode_StatusCode_ModuleClose
			}
			currencyID = 108
		}
		if currency.Price < 0 || currency.CurrencyID < 0 || currencyID == 0 && currency.Price != 0 {
			return nil, nil, proto.StatusCode_StatusCode_ModuleClose
		}
		for i := uint32(0); i < times; i++ {
			price := configuredPrice
			if (shop == 19000 && grid >= 1 && grid <= 9 && state.PoolID == 19000+grid &&
				currency.CurrencyID == 6019 && (currency.IncreasingID == 19001 || currency.IncreasingID == 19002)) ||
				(shop == 19300 && (grid == 5 || grid >= 16 && grid <= 25) && state.PoolID == 19300+grid &&
					currency.CurrencyID == 6030 && uint32(currency.IncreasingID) == state.PoolID) {
				// These grids store only prices after the first purchase. The
				// base price plus those rows cover exactly the configured cap.
				if bought := state.BuyTimes + i; bought > 0 {
					var ok bool
					price, ok = gdconf.ShopIncreasingPrice(uint32(currency.IncreasingID), bought-1)
					if !ok {
						return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
					}
				}
			} else if currency.IncreasingID > 0 {
				var ok bool
				price, ok = gdconf.ShopIncreasingPrice(uint32(currency.IncreasingID), state.BuyTimes+i)
				if !ok {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
			}
			if price < 0 || costs[currencyID] > math.MaxInt64-price {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			if price > 0 {
				costs[currencyID] += price
			}
		}
	}
	// The native shop asks the player to confirm a 1:1 diamond shortfall,
	// then sends the same ShopBuyReq. This is limited to that request path;
	// generic resource transactions do not silently exchange currencies.
	diamondShortfall := int64(0)
	if required := costs[102]; required > 0 {
		var stars int64
		if owned := quote.GetItemModel().GetItemBaseInfo(102); owned != nil {
			stars = owned.Num
		}
		if stars < 0 {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		if stars < required {
			diamondShortfall = required - stars
			if costs[108] > math.MaxInt64-diamondShortfall {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			costs[108] += diamondShortfall
			if stars == 0 {
				delete(costs, 102)
			} else {
				costs[102] = stars
			}
		}
	}
	rewards := []gdconf.ActivityReward{{ItemID: item, ItemNum: int64(choice.ItemNum) * int64(times)}}
	if giftID != 0 {
		rewards = nil
	}
	if choice.AddItemID > 0 && choice.AddItemNum > 0 {
		rewards = append(rewards, gdconf.ActivityReward{ItemID: uint32(choice.AddItemID), ItemNum: int64(choice.AddItemNum) * int64(times)})
	}
	if characterPass != 0 {
		rewards = nil
	}
	commitPurchase := func(p *Player) proto.StatusCode {
		if characterPass != 0 {
			p.GetCharacterModel().GetCharacterInfo(characterPass).IsUnlockPayment = true
		}
		v := p.ShopGridState(shop, grid, now)
		v.BuyTimes += times
		v.LifetimeTimes += times
		v.PoolIndex = uint32(choice.Index)
		return 1
	}
	var granted, changed []*proto.ItemDetail
	var status proto.StatusCode
	if giftID != 0 {
		// quote is detached: cost, contents and limit changes are published
		// together only after the single database commit below succeeds.
		granted, changed, status = quote.ActivityTransaction(costs, nil, nil)
		if status == 1 && len(rewards) > 0 {
			var items, updates []*proto.ItemDetail
			items, updates, status = quote.giftGrant(giftID, nil, rewards)
			granted, changed = append(granted, items...), append(changed, updates...)
		}
		for _, opening := range giftOpenings {
			if status != 1 {
				break
			}
			var items, updates []*proto.ItemDetail
			items, updates, status = quote.giftGrant(opening.giftID, nil, opening.rewards)
			granted, changed = append(granted, items...), append(changed, updates...)
		}
		if status == 1 {
			status = commitPurchase(quote)
		}
	} else {
		granted, changed, status = quote.shopPurchaseTransaction(shop, grid, state.PoolID, choice, costs, rewards, commitPurchase)
	}
	if status != 1 {
		return nil, nil, status
	}
	historicalOrder := false
	if len(choice.ShopCurrencyItem) == 1 && choice.ShopCurrencyItem[0].CurrencyID == 0 && choice.ShopCurrencyItem[0].Price > 0 {
		if quote.VirtualPaidOrders < math.MaxUint32 {
			quote.VirtualPaidOrders++
		}
		if value := costs[108]; value > 0 && value == int64(choice.ShopCurrencyItem[0].Price)*int64(times)/10 {
			historicalOrder = quote.RecordHistoricalDiamondOrder(value, now)
		}
		bonus, updates, code := quote.ChargeKoiPurchase(int64(choice.ShopCurrencyItem[0].Price)*int64(times), now)
		if code != 1 {
			return nil, nil, code
		}
		granted = append(granted, bonus...)
		changed = append(changed, updates...)
	}
	// Several nested components may update the same stack. Publish the final
	// inventory total once, while preserving every distinct equipment instance.
	changed = finalShopNotices(quote, changed)
	if gdconf.ShopLifeWeaponAllowed(shop, grid, state.PoolID, uint32(choice.Index), item) {
		changed = append(changed, quote.SelectOwnedLifeTools()...)
	}
	if diamondShortfall > 0 {
		for _, id := range []uint32{102, 108} {
			found := false
			for _, value := range changed {
				if base := value.GetMainItem().GetBaseItem(); base != nil && base.ItemId == id {
					found = true
				}
			}
			if !found {
				value := quote.GetItemModel().GetItemBaseInfo(id)
				if value == nil {
					value = &ItemBaseInfo{ItemId: id, ItemType: proto.EBagItemTag_EBagItemTag_Currency, PackType: proto.PackType_PackType_Inventory}
				}
				changed = append(changed, value.ItemDetail())
			}
		}
	}
	snapshot, e := json.Marshal(quote)
	if e != nil || db.CommitRewardSnapshot(s.UserId, snapshot, nil) != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	publishActivityPlayer(s, quote)
	if historicalOrder || shop == 19100 && item == 6019 {
		s.ActivityDirty = true
	}
	return granted, changed, 1

}

func finalShopNotices(player *Player, values []*proto.ItemDetail) []*proto.ItemDetail {
	indexes := map[uint32]int{}
	var out []*proto.ItemDetail
	for _, value := range values {
		if base := value.GetMainItem().GetBaseItem(); base != nil {
			if actual := player.GetItemModel().GetItemBaseInfo(base.ItemId); actual != nil {
				value = actual.ItemDetail()
			}
			if index, exists := indexes[base.ItemId]; exists {
				out[index] = value
				continue
			}
			indexes[base.ItemId] = len(out)
		}
		out = append(out, value)
	}
	return out
}
func (s *Player) OwnsShopItem(id uint32) bool {
	i := s.GetItemModel()
	if v := i.GetItemBaseInfo(id); v != nil && v.Num > 0 {
		return true
	}
	for _, v := range i.GetItemWeaponMap() {
		if v != nil && v.WeaponId == id {
			return true
		}
	}
	for _, v := range i.GetItemArmorMap() {
		if v != nil && v.ArmorId == id {
			return true
		}
	}
	for _, v := range i.GetItemPosterMap() {
		if v != nil && v.PosterId == id {
			return true
		}
	}
	if v := i.GetItemFashionMap()[id]; v != nil {
		return true
	}
	if s.Chat != nil && s.Chat.UnLockExpression[id] != nil {
		return true
	}
	if s.Character != nil && s.Character.GetCharacterInfo(id) != nil {
		return true
	}
	return false
}
