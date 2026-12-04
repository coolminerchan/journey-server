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
	ids := map[uint32]bool{}
	for _, id := range plan.Grant {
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
		if header == nil || currencies[v.Shop] != v.Currency || v.Currency <= 0 || v.Price <= 0 || v.Amount != 1 || v.Limit != -1 || v.Index != 1 || v.Item <= 0 || v.Grid != v.Item+1000000 || v.Pool != v.Item+10000000 || v.Order != v.Grid || ids[uint32(v.Item)] {
			return fmt.Errorf("invalid furniture offer shop=%d grid=%d", v.Shop, v.Grid)
		}
		gid := uint32(header.GridID)
		item := g.Excel.Item.ItemMap[uint32(v.Item)]
		if item == nil || item.NewBagItemTag != 34 || item.GetRelateID() != v.Item || gridBuckets[gid] == nil || shop.Grid[gid] == nil || shop.Grid[gid][uint32(v.Grid)] != nil || shop.Pool[uint32(v.Pool)] != nil {
			return fmt.Errorf("invalid furniture resource binding for %d", v.Item)
		}
		ids[uint32(v.Item)] = true
		grid := &excel.ShopGridConfigureItem{GridID: v.Grid, Index: v.Order, ShopPoolID: v.Pool, BuyMaxCount: v.Limit}
		pool := &excel.ShopPoolConfigureItem{ItemID: v.Item, ItemNum: v.Amount, Index: v.Index, IsRepeatedInBag: true, MinLevel: 1, MaxLevel: 100, Discount: 1, ShowDiscount: 1, ShopCurrencyItem: []*excel.ShopCurrencyItems{{CurrencyID: v.Currency, Price: v.Price}}}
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
