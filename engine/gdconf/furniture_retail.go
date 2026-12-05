package gdconf

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gucooing/lolo/protocol/excel"
	"os"
	"path/filepath"
)

//go:embed FurnitureRetailPlan.json
var furnitureRetailManifest []byte

//go:embed CommissionPassFashion.json
var commissionPassFashion []byte

//go:embed WardrobeRetailOffers.json
var wardrobeRetailManifest []byte

type FurnitureRetailOffer struct {
	Shop     int32 `json:"shop_id"`
	Grid     int32 `json:"grid_id"`
	Pool     int32 `json:"pool_id"`
	Index    int32 `json:"pool_index"`
	Item     int32 `json:"item_id"`
	Amount   int32 `json:"amount"`
	Currency int32 `json:"currency_id"`
	Price    int32 `json:"price"`
	Limit    int32 `json:"buy_limit"`
	Order    int32 `json:"sort_index"`
}

func (g *GameConfig) appendFurnitureRetail(shop *Shop) error {
	raw, err := os.ReadFile(filepath.Join(g.excelPath, "Shop.json"))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != "be5b44c402dfa3c89186fe4e171342fba94a8a01ce85566dffeb821bdfff4072" {
		return nil
	}
	var plan struct {
		Add   []FurnitureRetailOffer `json:"add"`
		Grant []uint32               `json:"unified_grant_ids"`
	}
	if err := json.Unmarshal(furnitureRetailManifest, &plan); err != nil {
		return err
	}
	if len(plan.Add) != 436 || len(plan.Grant) != 155 {
		return fmt.Errorf("invalid furniture retail manifest counts")
	}
	var fashionIDs []int32
	if err := json.Unmarshal(commissionPassFashion, &fashionIDs); err != nil {
		return err
	}
	fashion := make(map[int32]bool, len(fashionIDs))
	for _, id := range fashionIDs {
		fashion[id] = true
		plan.Add = append(plan.Add, FurnitureRetailOffer{Shop: 18000, Grid: id + 1000000, Pool: id + 10000000, Index: 1, Item: id, Amount: 1, Currency: 109, Price: 100, Limit: 1, Order: id + 1000000})
	}
	var showroom []FurnitureRetailOffer
	if err := json.Unmarshal(wardrobeRetailManifest, &showroom); err != nil {
		return err
	}
	shop.wardrobeRetail = make(map[[2]uint32]bool, len(showroom))
	pendingFurniture := make(map[uint32]bool, len(plan.Grant))
	for _, id := range plan.Grant {
		pendingFurniture[id] = true
	}
	for _, v := range showroom {
		id := uint32(v.Item)
		if OriginalUnavailableOutfit(id) {
			fashion[v.Item] = true
		} else if !pendingFurniture[id] {
			return fmt.Errorf("unexpected supplemental shop item %d", id)
		} else {
			delete(pendingFurniture, id)
		}
		shop.wardrobeRetail[[2]uint32{uint32(v.Shop), uint32(v.Grid)}] = true
		plan.Add = append(plan.Add, v)
	}
	ids := map[uint32]bool{}
	for id := range pendingFurniture {
		if id == 0 || ids[id] {
			return fmt.Errorf("invalid furniture grant id %d", id)
		}
		ids[id] = true
	}
	currencies := map[int32]int32{18000: 109, 500: 102, 900: 108, 1000: 119}
	shop.furnitureRetail = make(map[[2]uint32]FurnitureRetailOffer, len(plan.Add))
	gridBuckets := map[uint32]*excel.ShopGridConfigure{}
	for _, row := range shop.all.GetGrid().GetDatas() {
		gridBuckets[uint32(row.ID)] = row
	}
	for _, v := range plan.Add {
		header := shop.Info[uint32(v.Shop)]
		tag, limit := int32(34), int32(-1)
		if fashion[v.Item] {
			tag, limit = 21, 1
		}
		if header == nil || currencies[v.Shop] != v.Currency || v.Currency <= 0 || v.Price <= 0 || v.Amount != 1 || v.Limit != limit || v.Index != 1 || v.Item <= 0 || v.Grid != v.Item+1000000 || v.Pool != v.Item+10000000 || v.Order != v.Grid || ids[uint32(v.Item)] {
			return fmt.Errorf("invalid furniture offer shop=%d grid=%d", v.Shop, v.Grid)
		}
		gid := uint32(header.GridID)
		item := g.Excel.Item.ItemMap[uint32(v.Item)]
		if item == nil || item.NewBagItemTag != tag || item.GetRelateID() != v.Item || gridBuckets[gid] == nil || shop.Grid[gid] == nil || shop.Grid[gid][uint32(v.Grid)] != nil || shop.Pool[uint32(v.Pool)] != nil {
			return fmt.Errorf("invalid furniture resource binding for %d", v.Item)
		}
		ids[uint32(v.Item)] = true
		grid := &excel.ShopGridConfigureItem{GridID: v.Grid, Index: v.Order, ShopPoolID: v.Pool, BuyMaxCount: v.Limit}
		pool := &excel.ShopPoolConfigureItem{ItemID: v.Item, ItemNum: v.Amount, Index: v.Index, IsRepeatedInBag: !fashion[v.Item], MinLevel: 1, MaxLevel: 100, Discount: 1, ShowDiscount: 1, ShopCurrencyItem: []*excel.ShopCurrencyItems{{CurrencyID: v.Currency, Price: v.Price}}}
		gridBuckets[gid].Items = append(gridBuckets[gid].Items, grid)
		shop.all.Pool.Datas = append(shop.all.Pool.Datas, &excel.ShopPoolConfigure{ID: v.Pool, Items: []*excel.ShopPoolConfigureItem{pool}})
		shop.Grid[gid][uint32(v.Grid)] = grid
		shop.Pool[uint32(v.Pool)] = map[uint32]*excel.ShopPoolConfigureItem{uint32(v.Index): pool}
		shop.furnitureRetail[[2]uint32{uint32(v.Shop), uint32(v.Grid)}] = v
	}
	for _, row := range shop.all.GetShop().GetDatas() {
		if row.ID == 18000 {
			return nil
		}
	}
	shop.all.Shop.Datas = append(shop.all.Shop.Datas, &excel.ShopConfigure{ID: 18000})
	return nil
}

func IsFurnitureRetailGrid(shop, grid uint32) bool {
	if cc == nil || cc.Excel == nil || cc.Excel.Shop == nil {
		return false
	}
	_, ok := cc.Excel.Shop.furnitureRetail[[2]uint32{shop, grid}]
	return ok
}

func WardrobeRetailItem(shop, grid uint32) uint32 {
	if !IsFurnitureRetailGrid(shop, grid) {
		return 0
	}
	key := [2]uint32{shop, grid}
	if !cc.Excel.Shop.wardrobeRetail[key] {
		return 0
	}
	return uint32(cc.Excel.Shop.furnitureRetail[key].Item)
}
func IsCommissionPassFashionGrid(shop, grid uint32) bool {
	if !IsFurnitureRetailGrid(shop, grid) {
		return false
	}
	return cc.Excel.Shop.furnitureRetail[[2]uint32{shop, grid}].Limit == 1
}
