package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) LockEquip(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.LockEquipReq)
	rsp := &proto.LockEquipRsp{}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			if req.InstanceId != 0 {
				items := p.GetItemModel()
				switch req.EquipType {
				case proto.LockEquip_EquipType_LockEquip_EquipType_Weapon:
					if row := items.GetItemWeaponInfo(req.InstanceId); row != nil && row.ItemBaseInfo != nil && row.InstanceId == req.InstanceId && row.WeaponSystemType != 8 {
						row.IsLock = !row.IsLock
						return nil, []*proto.ItemDetail{row.ItemDetail()}, proto.StatusCode_StatusCode_Ok
					}
				case proto.LockEquip_EquipType_LockEquip_EquipType_Armor:
					if row := items.GetItemArmorInfo(req.InstanceId); row != nil && row.ItemBaseInfo != nil && row.InstanceId == req.InstanceId {
						row.IsLock = !row.IsLock
						return nil, []*proto.ItemDetail{row.ItemDetail()}, proto.StatusCode_StatusCode_Ok
					}
				}
			}
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		})
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) { rsp.Status = status })
}
