package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) AbilityBadgeList(s *model.Player, msg *alg.GameMsg) {
	rsp := journeyBadgeList(s)
	rsp.Status = proto.StatusCode_StatusCode_Ok
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) notifyAbilityUnlocks(s *model.Player, items []*proto.ItemDetail) {
	seen := map[uint32]bool{}
	for _, item := range items {
		main := item.GetMainItem()
		if main.GetBaseItem().GetNum() <= 0 {
			continue
		}
		if cfg := gdconf.GetAbilityByItemId(main.GetItemId()); cfg != nil && !seen[uint32(cfg.ID)] {
			seen[uint32(cfg.ID)] = true
			g.send(s, 0, &proto.PlayerAbilityUnlockNotice{Status: 1, AbilityId: uint32(cfg.ID)})
		}
	}
}

func (g *Game) PlayerAbilityList(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.PlayerAbilityListRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		AbilityList: s.PlayerAbilities(),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) PlayerAbilityLevelUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlayerAbilityLevelUpReq)
	rsp := &proto.PlayerAbilityLevelUpRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if previous, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if previous != nil {
			g.send(s, msg.PacketId, previous)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	rsp.Ability, rsp.Items, rsp.Status = s.UpgradeAbility(req.AbilityId)
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		s.RecordActivityEvent(138, req.AbilityId, 1)
		g.notifyDungeonRewards(s, rsp.Items)
	}
}
