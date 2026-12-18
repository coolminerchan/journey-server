package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) AbilityBadgePageBoxActive(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbilityBadgePageBoxActiveReq)
	rsp := &proto.AbilityBadgePageBoxActiveRsp{Status: proto.StatusCode_StatusCode_BadReq, Page: req.Page, BoxId: req.BoxId}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if old != nil {
			g.send(s, msg.PacketId, old)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	quests := map[uint32]bool{}
	scene := g.worldHistoryScene(s)
	rsp.Items, changed, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return journeyActivateBadge(p, req.Page, req.BoxId, scene, quests)
	})
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		s.SetActiveTime()
		g.questNotice(s, quests, changed)
	}
}
func (g *Game) AbilityBadgePageReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbilityBadgePageRewardReq)
	rsp := &proto.AbilityBadgePageRewardRsp{Status: proto.StatusCode_StatusCode_BadReq, Page: req.Page}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if old != nil {
			g.send(s, msg.PacketId, old)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return p.ClaimNebulaPage(req.Page)
	})
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}
}
func (g *Game) AbilityBadgeAchieveReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbilityBadgeAchieveRewardReq)
	rsp := &proto.AbilityBadgeAchieveRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if old != nil {
			g.send(s, msg.PacketId, old)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	var selected []uint32
	rsp.Items, changed, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		var items, delta []*proto.ItemDetail
		var status proto.StatusCode
		selected, items, delta, status = p.ClaimNebulaTasks(req.AchieveIds)
		return items, delta, status
	})
	if rsp.Status == 1 {
		rsp.AchieveIds = selected
	}
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}
}
