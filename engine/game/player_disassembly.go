package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) EquipDisassemble(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.EquipDisassembleReq)
	rsp := &proto.EquipDisassembleRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if cached, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.DisassembleEquipment(req.WeaponIds, req.ArmorIds)
	if rsp.Status == 1 {
		rsp.WeaponIds = append([]uint32{}, req.WeaponIds...)
		rsp.ArmorIds = append([]uint32{}, req.ArmorIds...)
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		g.PackNoticeByItems(s, changed)
	}
}
