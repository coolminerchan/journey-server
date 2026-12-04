package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

// The client queries energy both when opening production and after crafting.
// Return the same inventory balance used by production, without granting energy
// or creating a missing inventory entry as a side effect of reading it.
func resourceItem(s *model.Player, id uint32) *proto.ItemDetail {
	if s.Item != nil {
		if item := s.Item.ItemBaseInfo[id]; item != nil {
			return item.ItemDetail()
		}
	}
	return (&model.ItemBaseInfo{ItemId: id, ItemType: proto.EBagItemTag_EBagItemTag_Currency, PackType: proto.PackType_PackType_Inventory}).ItemDetail()
}

func (g *Game) PlayerEnergyInfo(s *model.Player, msg *alg.GameMsg) {
	g.send(s, msg.PacketId, &proto.PlayerEnergyInfoRsp{
		Status: proto.StatusCode_StatusCode_Ok, EnergyItem: resourceItem(s, 11),
	})
}

// Purchases are not implemented. Complete the request explicitly and never
// charge currency or reset a restored energy balance.
func (g *Game) PlayerEnergyBuy(s *model.Player, msg *alg.GameMsg) {
	g.send(s, msg.PacketId, &proto.PlayerEnergyBuyRsp{Status: proto.StatusCode_StatusCode_ModuleClose})
}

func (g *Game) PlayerVitalityBuy(s *model.Player, msg *alg.GameMsg) {
	g.send(s, msg.PacketId, &proto.PlayerVitalityBuyRsp{Status: proto.StatusCode_StatusCode_ModuleClose})
}
