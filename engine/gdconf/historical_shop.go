package gdconf

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed HistoricalShopPolicy.json
var historicalShopJSON []byte

type historicalShopCatalog struct {
	shops  map[uint32]bool
	offers map[[5]uint32]bool
}

// Only the calendar is relaxed. Active grid selection, ownership, pricing and
// purchase history still use the canonical offer and the player's normal ledger.
func (g *GameConfig) loadHistoricalShops() error {
	var file struct {
		Version  int         `json:"version"`
		ShopSHA  string      `json:"shop_sha256"`
		Reopened []uint32    `json:"reopen_shops"`
		Offers   [][5]uint32 `json:"offers"`
	}
	if err := json.Unmarshal(historicalShopJSON, &file); err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(g.excelPath, "Shop.json"))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != file.ShopSHA {
		// Older tables keep their original availability.
		return nil
	}
	if file.Version != 1 || len(file.Offers) == 0 {
		return fmt.Errorf("invalid historical shop policy")
	}
	registered := map[uint32]bool{}
	for _, row := range g.Excel.Shop.all.GetShop().GetDatas() {
		registered[uint32(row.ID)] = true
	}
	catalog := &historicalShopCatalog{shops: map[uint32]bool{}, offers: map[[5]uint32]bool{}}
	for _, key := range file.Offers {
		shop, grid, pool, index, item := key[0], key[1], key[2], key[3], key[4]
		header := g.Excel.Shop.Info[shop]
		if !registered[shop] || header == nil || header.NewShopType != 0 {
			return fmt.Errorf("historical shop %d unavailable", shop)
		}
		slot := g.Excel.Shop.Grid[uint32(header.GridID)][grid]
		def := g.Excel.Shop.Pool[pool][index]
		if slot == nil || (uint32(slot.ShopPoolID) != pool && uint32(slot.FirstBuyShopPoolID) != pool) ||
			def == nil || uint32(def.ItemID) != item || item == 0 || def.ItemNum <= 0 ||
			g.Excel.Item.ItemMap[item] == nil || catalog.offers[key] {
			return fmt.Errorf("historical shop binding %v unavailable", key)
		}
		catalog.offers[key] = true
	}
	for _, shop := range file.Reopened {
		def := g.Excel.Shop.Info[shop]
		if !registered[shop] || def == nil || def.NewShopType != 0 || def.ClosingTime == "" || catalog.shops[shop] {
			return fmt.Errorf("historical shop calendar %d unavailable", shop)
		}
		catalog.shops[shop] = true
	}
	g.historicalShops = catalog
	return nil
}

func HistoricalShopOpen(shop uint32) bool {
	return HistoricalShopManaged(shop) && operatingShopEnabled(GetActivityCatalog(), GetActivityPolicy(), shop)
}

func HistoricalShopManaged(shop uint32) bool {
	return cc != nil && cc.historicalShops != nil && cc.historicalShops.shops[shop]
}

// Only these dedicated ordinary shops use the operating page's explicit
// Open(QuestID) route. Links to shared permanent stores do not own their calendar.
var operatingShops = [...]struct{ shop, activity uint32 }{
	{20100, 260326022}, {20200, 260326021}, {20300, 260430021},
}

func operatingShopID(r ActivityDefinition) uint32 {
	if r.NewActivityType != 5 || r.ActivityID != 4 || r.QuestID == 0 {
		return 0
	}
	for _, link := range operatingShops {
		if link.activity == r.ID && link.shop == r.QuestID {
			return link.shop
		}
	}
	return 0
}

func operatingShopEnabled(c *ActivityCatalog, p *ActivityPolicy, shop uint32) bool {
	if c == nil || p == nil {
		return false
	}
	for _, link := range operatingShops {
		if link.shop == shop {
			return operatingShopID(c.Instances[link.activity]) == shop && p.Enabled(link.activity)
		}
	}
	return false
}

// Prior policies could not select these rows. Preserve the two anniversary
// shops for that upgrade; a newly saved selection, including empty, wins.
func (c *ActivityCatalog) MigrateOperatingShopPolicy(p *ActivityPolicy) {
	if p.ShopCalendarVersion != 0 {
		return
	}
	p.ShopCalendarVersion = 1
	if c == nil {
		return
	}
	for _, link := range operatingShops[:2] {
		if !p.Enabled(link.activity) && operatingShopID(c.Instances[link.activity]) == link.shop {
			p.Activities = append(p.Activities, link.activity)
		}
	}
}

func HistoricalShopOffer(shop, grid, pool, index, item uint32) bool {
	return cc != nil && cc.historicalShops != nil && cc.historicalShops.offers[[5]uint32{shop, grid, pool, index, item}]
}
