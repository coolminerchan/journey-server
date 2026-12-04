package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) TempPackSort(s *model.Player, msg *alg.GameMsg) {
	_, _, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		p.TempPackSorted = true
		return nil, nil, 1
	})
	g.send(s, msg.PacketId, &proto.TempPackSortRsp{Status: status, TempPack: s.PendingTempPack()})
}

func (g *Game) TempPackItemDrop(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TempPackItemDropReq)
	if req.Index >= 0x40000000 && s.WorldTemp != nil {
		_, _, status := s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			if shadow.DiscardWorldTemp(req.Index) {
				return nil, nil, 1
			}
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		})
		g.send(s, msg.PacketId, &proto.TempPackItemDropRsp{Status: status, TempPack: s.PendingTempPack()})
		return
	}
	status := proto.StatusCode_StatusCode_BadReq
	if s.DiscardWorldTemp(req.Index) || s.DungeonRun.DiscardTempItem(req.Index) {
		status = 1
		s.SavePlayer()
	}
	g.send(s, msg.PacketId, &proto.TempPackItemDropRsp{Status: status, TempPack: s.PendingTempPack()})
}

func (g *Game) TempPackItemStore(s *model.Player, msg *alg.GameMsg) {
	if s.WorldTemp != nil && (len(s.WorldTemp.Items) > 0 || s.DungeonRun == nil || s.DungeonRun.Exited || s.DungeonRun.Abandoned || s.DungeonRun.Receipt != nil) {
		items, changed, status := s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			return shadow.StoreWorldTemp()
		})
		g.send(s, msg.PacketId, &proto.TempPackItemStoreRsp{Status: status, Items: items})
		if status == 1 {
			g.send(s, 0, &proto.PackNotice{Status: 1, IsClearTempPack: true, Items: changed})
			s.SetActiveTime()
		}
		return
	}
	wasSettled := s.DungeonRun != nil && s.DungeonRun.Receipt != nil
	rsp, changed := g.settleDungeon(s)
	response := &proto.TempPackItemStoreRsp{Status: rsp.Status}
	if !wasSettled {
		response.Items = rsp.Rewards
	}
	g.send(s, msg.PacketId, response)
	if changed != nil {
		g.notifyDungeonRewards(s, changed)
	}
}

func (g *Game) TempPackWearEquip(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TempPackWearEquipReq)
	rsp := &proto.TempPackWearEquipRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	char := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if char != nil && req.Index != 0 {
		_, items, code := g.commitEquipmentPreset(s, req.CharId, char.InUseEquipmentPresetIndex, nil, req.Index)
		rsp.Status = code
		if code == 1 {
			g.send(s, 0, &proto.PackNotice{Status: 1, Items: items})
		}
	}
	rsp.TempPack = s.PendingTempPack()
}
