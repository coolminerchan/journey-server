package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Cash-priced goods use the owner's explicit local 1 RMB = 10 diamonds rule.
// This never creates a payment order and excludes diamond-recharge products.
type CashShopBinding struct {
	ShopID      uint32 `json:"shop_id"`
	GridID      uint32 `json:"grid_id"`
	PoolID      uint32 `json:"pool_id"`
	PoolIndex   uint32 `json:"pool_index"`
	ItemID      uint32 `json:"item_id"`
	RMBFen      int64  `json:"rmb_fen"`
	DiamondCost int64  `json:"diamond_cost"`
}

type CashShopPolicy struct {
	Version          uint32            `json:"version"`
	Source           string            `json:"source"`
	ShopTableSHA256  string            `json:"shop_table_sha256"`
	CurrencyID       uint32            `json:"currency_id"`
	RMBFenPerDiamond int64             `json:"rmb_fen_per_diamond"`
	Bindings         []CashShopBinding `json:"bindings"`
	prices           map[[5]uint32]CashShopBinding
}

func (g *GameConfig) loadCashShopPolicy() error {
	raw, err := os.ReadFile(filepath.Join(g.configPath, "CashShopPolicy.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) > 256*1024 {
		return fmt.Errorf("cash shop policy too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy CashShopPolicy
	if err = decoder.Decode(&policy); err != nil {
		return err
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF || policy.Version != 1 || policy.Source != "user-authorized/local" || policy.CurrencyID != 108 || policy.RMBFenPerDiamond != 10 || len(policy.Bindings) == 0 || len(policy.Bindings) > 1000 {
		return fmt.Errorf("invalid cash shop policy")
	}
	table, err := os.ReadFile(filepath.Join(g.excelPath, "Shop.json"))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(table)
	if hex.EncodeToString(digest[:]) != policy.ShopTableSHA256 {
		return fmt.Errorf("cash shop table SHA mismatch")
	}
	policy.prices = map[[5]uint32]CashShopBinding{}
	for _, binding := range policy.Bindings {
		key := [5]uint32{binding.ShopID, binding.GridID, binding.PoolID, binding.PoolIndex, binding.ItemID}
		info := g.Excel.Shop.Info[binding.ShopID]
		if info == nil {
			return fmt.Errorf("cash shop binding has no shop")
		}
		grid := g.Excel.Shop.Grid[uint32(info.GridID)][binding.GridID]
		row := g.Excel.Shop.Pool[binding.PoolID][binding.PoolIndex]
		product := g.Excel.Item.ItemMap[binding.ItemID]
		if _, exists := policy.prices[key]; exists || grid == nil || row == nil || (uint32(grid.ShopPoolID) != binding.PoolID && uint32(grid.FirstBuyShopPoolID) != binding.PoolID) || binding.ItemID == 0 || binding.ItemID == 108 || row.ItemID != int32(binding.ItemID) || row.ItemNum <= 0 || product == nil || product.NewBagItemTag == 47 || product.NewBagItemTag == 48 || len(row.ShopCurrencyItem) != 1 || row.ShopCurrencyItem[0].CurrencyID != 0 || int64(row.ShopCurrencyItem[0].Price) != binding.RMBFen || binding.RMBFen <= 0 || binding.RMBFen%10 != 0 || binding.DiamondCost != binding.RMBFen/10 {
			return fmt.Errorf("cash shop binding mismatch: %v", key)
		}
		policy.prices[key] = binding
	}
	g.CashShop = &policy
	return nil
}

func CashShopPrice(shop, grid, pool, index, item uint32, rmbFen int64) (int64, bool) {
	if cc == nil || cc.CashShop == nil {
		return 0, false
	}
	row, ok := cc.CashShop.prices[[5]uint32{shop, grid, pool, index, item}]
	return row.DiamondCost, ok && rmbFen == row.RMBFen
}

func GetCashShopPolicy() *CashShopPolicy {
	if cc == nil {
		return nil
	}
	return cc.CashShop
}
