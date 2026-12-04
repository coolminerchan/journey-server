package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) ItemUse(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ItemUseReq)
	rsp := &proto.ItemUseRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
		if changed != nil {
			g.notifyDungeonRewards(s, changed)
		}
	}()
	if req.Num == 0 || req.Num > 1000 {
		return
	}
	item := gdconf.GetItemConfigure(req.ItemId)
	if item == nil {
		return
	}
	if proto.EBagItemTag(item.NewBagItemTag) == proto.EBagItemTag_EBagItemTag_Gift {
		rsp.Items, changed, rsp.Status = s.UseGiftBag(req.ItemId, req.Num, req.ChooseItemId)
		return
	}
	if req.ChooseItemId != 0 {
		return
	}
	resource := uint32(0)
	switch proto.EBagItemTag(item.NewBagItemTag) {
	case proto.EBagItemTag_EBagItemTag_PetGrid:
		changed, rsp.Status = g.expandPetBag(s, req.ItemId, req.Num)
		return
	case proto.EBagItemTag_EBagItemTag_MonthlyCard:
		if req.ItemId != 127 || !gdconf.GetGameplayRules().VirtualMonthCardEnabled {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		_, changed, rsp.Status = s.UseMonthCard(req.Num, time.Now())
		if rsp.Status == 1 {
			g.send(s, 0, &proto.MonthCardNotice{Status: 1, OverDueTime: s.MonthCard.Expires, IsRewardToday: s.MonthCard.ClaimedToday(time.Now())})
		}
		return
	case proto.EBagItemTag_EBagItemTag_Food:
		_, changed, rsp.Status = s.UseFood(req.ItemId, req.Num, time.Now())
		if rsp.Status == 1 {
			s.RecordActivityEvent(75, req.ItemId, uint64(req.Num))
			g.send(s, 0, &proto.PlayerBuffNotice{Status: 1, PlayerBuffs: s.PlayerFoodBuffs(time.Now())})
		}
		return
	case proto.EBagItemTag_EBagItemTag_Vitality:
		resource = 10
	case proto.EBagItemTag_EBagItemTag_Energy:
		resource = 11
	default:
		rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		return
	}
	if item.RelateID <= 0 {
		return
	}
	target := gdconf.GetItemConfigure(resource)
	if target == nil {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	amount := int64(item.RelateID) * int64(req.Num)
	grant, updates, status := s.LifeTransaction(map[uint32]int64{req.ItemId: int64(req.Num)}, []model.LifeBalance{{ID: resource, Count: amount, Tag: proto.EBagItemTag(target.NewBagItemTag)}}, func() {})
	rsp.Status = status
	rsp.Items = grant
	if status == 1 {
		changed = updates
	}
}
