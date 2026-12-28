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
	case proto.EBagItemTag_EBagItemTag_TeleportKey:
		dungeon := keyedResourceDungeons[req.ItemId]
		if req.Num != 1 || dungeon == 0 || item.RelateID != int32(req.ItemId) {
			return
		}
		sp := g.getWordInfo().getScenePlayer(s)
		if sp == nil || sp.CurScene == nil {
			return
		}
		if _, world := sp.CurScene.(*model.ScenePlayerInfo); !world {
			return
		}
		if sp.CurScene.GetSceneId() != 1 && !s.CanEnterScene(1) {
			rsp.Status = proto.StatusCode_StatusCode_DungeonUnlock
			return
		}
		scene := gdconf.GetDungeonSceneInfo(dungeon)
		if gdconf.GetDungeonConfigure(dungeon) == nil || scene == nil || len(scene.Info.GetBorn()) == 0 {
			rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
			return
		}
		_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			owned := p.GetItemModel().GetItemBaseInfo(req.ItemId)
			if owned == nil || owned.Num < 1 {
				return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
			}
			p.PendingResourceKey = req.ItemId
			return nil, nil, proto.StatusCode_StatusCode_Ok
		})
		if rsp.Status == 1 {
			rsp.DungeonId = dungeon
		}
		return
	case proto.EBagItemTag_EBagItemTag_Agentia:
		now := time.Now()
		if item.RelateID != int32(req.ItemId) {
			return
		}
		_, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			return p.UseFashionPotion(req.ItemId, req.Num, now)
		})
		if rsp.Status == 1 {
			g.send(s, 0, &proto.PlayerBuffNotice{Status: 1, PlayerBuffs: s.PlayerFoodBuffs(now)})
		}
		return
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
		if resource == 10 {
			s.RecordActivityEvent(146, req.ItemId, 1)
		} else if resource == 11 {
			s.RecordActivityEvent(147, req.ItemId, 1)
		}
	}
}

// The four seasonal keys identify their destinations in the shipped item descriptions.
var keyedResourceDungeons = map[uint32]uint32{711: 9710301, 712: 9720301, 713: 9730301, 714: 9740301}

func resourceDungeonKey(id uint32) uint32 {
	for key, destination := range keyedResourceDungeons {
		if id == destination {
			return key
		}
	}
	return 0
}
