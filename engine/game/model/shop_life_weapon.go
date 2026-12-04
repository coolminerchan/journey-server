package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

// BuyShop settles this detached purchase before saving its receipt and wallet.
func (s *Player) shopPurchaseTransaction(shop, grid, pool uint32, product *excel.ShopPoolConfigureItem, costs map[uint32]int64, rewards []gdconf.ActivityReward, commit func(*Player) proto.StatusCode) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	item := uint32(product.ItemID)
	if !gdconf.ShopLifeWeaponAllowed(shop, grid, pool, uint32(product.Index), item) {
		return s.ActivityTransaction(costs, rewards, commit)
	}
	if len(rewards) != 1 || rewards[0].ItemID != item || rewards[0].ItemNum != 1 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	return s.fixedLifeWeaponTransaction(item, costs, commit)
}
