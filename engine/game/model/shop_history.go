package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/proto"
)

// Purchase evidence records a lower bound; it never infers a purchase from an
// owned costume. Raw pages remain immutable, including unknown refresh periods.
func (s *Player) ImportShopMessage(message pb.Message) bool {
	if init, ok := message.(*proto.ShopInitNotice); ok && init.Status == 1 {
		added := false
		for _, shop := range init.PlayerShop {
			if shop != nil {
				added = s.ImportShopMessage(&proto.ShopInfoRsp{Status: 1, ShopId: shop.ShopId, Grids: shop.Grids}) || added
			}
		}
		return added
	}
	row, ok := message.(*proto.ShopInfoRsp)
	if !ok || row.Status != 1 || row.ShopId == 0 || len(row.Grids) == 0 || len(row.Grids) > 5000 {
		return false
	}
	seen := map[uint32]bool{}
	for _, grid := range row.Grids {
		if grid == nil || grid.GridId == 0 || grid.PoolId == 0 || grid.UpdateTime < 0 || seen[grid.GridId] {
			return false
		}
		seen[grid.GridId] = true
	}
	raw, err := pb.Marshal(row)
	if err != nil || len(raw) > 4<<20 {
		return false
	}
	sum := sha256.Sum256(raw)
	key := hex.EncodeToString(sum[:])
	shop := s.GetShopModel()
	if shop.PurchaseSources == nil {
		shop.PurchaseSources = map[string][]byte{}
	}
	if len(shop.PurchaseSources) >= 256 && shop.PurchaseSources[key] == nil {
		return false
	}
	shop.PurchaseSources[key] = raw
	return true
}

func (s *Player) MergeShopHistory(source *Player) {
	if source.Shop == nil {
		return
	}
	for _, raw := range source.Shop.PurchaseSources {
		var row proto.ShopInfoRsp
		if pb.Unmarshal(raw, &row) == nil {
			s.ImportShopMessage(&row)
		}
	}
}

func (s *Player) ObservedShopPurchaseGrids() int {
	seen := map[string]bool{}
	if s.Shop != nil {
		for _, raw := range s.Shop.PurchaseSources {
			var row proto.ShopInfoRsp
			if pb.Unmarshal(raw, &row) != nil || row.Status != 1 {
				continue
			}
			for _, grid := range row.Grids {
				if grid != nil && grid.BuyTimes > 0 {
					seen[fmt.Sprintf("%d/%d", row.ShopId, grid.GridId)] = true
				}
			}
		}
	}
	return len(seen)
}

// observedShopPurchases decodes each saved page once. The result belongs to the
// current operation, so a later import or purchase is visible on the next call.
func (s *Player) observedShopPurchases(shop uint32) map[uint32][]*proto.ShopGrid {
	if s.Shop == nil || len(s.Shop.PurchaseSources) == 0 {
		return nil
	}
	var purchases map[uint32][]*proto.ShopGrid
	for _, raw := range s.Shop.PurchaseSources {
		var row proto.ShopInfoRsp
		if pb.Unmarshal(raw, &row) != nil || row.Status != 1 || row.ShopId != shop {
			continue
		}
		for _, old := range row.Grids {
			if old != nil && old.BuyTimes > 0 {
				if purchases == nil {
					purchases = make(map[uint32][]*proto.ShopGrid)
				}
				purchases[old.GridId] = append(purchases[old.GridId], old)
			}
		}
	}
	return purchases
}

func mergeObservedShopGrid(rows []*proto.ShopGrid, regular, first uint32, period string, next int64, target *GridInfo) {
	for _, old := range rows {
		if old.PoolId != regular && (first == 0 || old.PoolId != first) {
			continue
		}
		// A positive purchase proves that first-buy is spent in any period.
		target.LifetimeTimes = max(target.LifetimeTimes, old.BuyTimes)
		update := old.UpdateTime
		if update > 0 && update < 100000000000 {
			update *= 1000
		}
		if period == "permanent" || next > 0 && update == next {
			target.BuyTimes = max(target.BuyTimes, old.BuyTimes)
		}
	}
}
