package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) ShopInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ShopInfoReq)
	rsp := &proto.ShopInfoRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		ShopId: req.ShopId,
		Grids:  make([]*proto.ShopGrid, 0),
	}
	defer g.send(s, msg.PacketId, rsp)

	now := time.Now()
	if !shopInfoAvailable(s, req.ShopId, now) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	ordered := gdconf.OrderedShopGridIDs(req.ShopId)
	ids := make([]uint32, 0, len(ordered))
	for _, id := range ordered {
		if !s.CanUseFurnitureRetailGrid(req.ShopId, id) || !s.CanUseReturningRetailGrid(req.ShopId, id, now) {
			continue
		}
		ids = append(ids, id)
	}
	rsp.Grids = s.VisibleShopGrids(req.ShopId, ids, now)
}

func shopInfoAvailable(s *model.Player, shop uint32, now time.Time) bool {
	if _, active := activeGiftShop(shop, now); active {
		return true
	}
	if row := gdconf.GetShopInfo(shop); row != nil && proto.EShopType(row.NewShopType) == proto.EShopType_EShopType_BattlePass {
		catalog, period, ok := activeActivity(gdconf.GetActivityPolicy().BattlePass, 3)
		return ok && catalog.Passes[period.Template()].ShopID == shop
	}
	return s.CanUseShop(shop, now)
}

func (g *Game) ShopBuy(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ShopBuyReq)
	rsp := &proto.ShopBuyRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		ShopId: req.ShopId,
		Grids:  nil,
		Items:  make([]*proto.ItemDetail, 0), // 结果
	}
	defer func() {
		if rsp.Grids == nil && rsp.Status == proto.StatusCode_StatusCode_Ok && gdconf.GetShopInfo(req.ShopId) != nil && gdconf.GetGrid(req.ShopId, req.GridId) != nil {
			if grid := s.GetShopModel().GetShopInfo(req.ShopId).GetGridInfo(req.GridId); grid != nil {
				rsp.Grids = grid.ShopGrid()
			}
		}
		g.send(s, msg.PacketId, rsp)
	}()
	if !s.CanUseFurnitureRetailGrid(req.ShopId, req.GridId) || !s.CanUseReturningRetailGrid(req.ShopId, req.GridId, time.Now()) || gdconf.GetShopInfo(req.ShopId) == nil || req.BuyTimes == 0 || req.BuyTimes > 1000 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	shopType := proto.EShopType(gdconf.GetShopInfo(req.ShopId).NewShopType)
	if shopType == proto.EShopType_EShopType_ActivityGift {
		now := time.Now()
		r, ok := activeGiftShop(req.ShopId, now)
		if !ok {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		changed, status := buyTieredGift(s, r, req, now)
		rsp.Status = status
		g.activityGranted(s, changed, status)
		return
	}
	if shopType == proto.EShopType_EShopType_RechargeShop {
		rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		return
	}
	if proto.EShopType(gdconf.GetShopInfo(req.ShopId).NewShopType) == proto.EShopType_EShopType_BattlePass {
		c, r, ok := activeActivity(gdconf.GetActivityPolicy().BattlePass, 3)
		if !ok || c.Passes[r.Template()].ShopID != req.ShopId {
			rsp.Status = proto.StatusCode_StatusCode_ActivityClose
			return
		}
		// A free premium track is already active in the login notice. Checking
		// that entitlement must never synthesize a purchase in the player's history.
		if gdconf.GetActivityPolicy().PremiumFree || s.ActivityPeriod(r.ID).HasBuy {
			rsp.Status = proto.StatusCode_StatusCode_BattlePassHasBuy
		} else {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		}
		return
	}

	if msg.PacketId != 0 {
		if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
			if v, ok := cached.(*proto.ShopBuyRsp); ok {
				restoreReply(rsp, v)
			} else {
				rsp.Status = proto.StatusCode_StatusCode_BadReq
			}
			return
		}
	}
	var changed []*proto.ItemDetail
	collectionPoints := func() int64 {
		if v := s.GetItemModel().GetItemBaseInfo(109); v != nil {
			return v.Num
		}
		return 0
	}
	previousPoints := collectionPoints()
	rsp.Items, changed, rsp.Status = s.BuyShop(req.ShopId, req.GridId, req.ItemId, req.BuyTimes, time.Now())
	if rsp.Status == 1 {
		rsp.Grids = s.ShopGridState(req.ShopId, req.GridId, time.Now()).ShopGrid()
		if collectionPoints() < previousPoints {
			s.RecordActivityEvent(153, 109, 1)
		}
		if msg.PacketId != 0 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		s.SetActiveTime()
		if shopType == proto.EShopType_EShopType_CharacterBp {
			if row := gdconf.GetCharacterInfoByShop(req.ShopId); row != nil {
				g.send(s, 0, &proto.CharacterBpBuyNotice{Status: 1, CharacterId: uint32(row.ID)})
			}
		}
		g.PackNoticeByItems(s, changed)
		g.koiNotice(s, time.Now())
		g.trackReferral(s, time.Now(), false)
	}

}

func (g *Game) CreatePayOrder(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.CreatePayOrderReq)
	rsp := &proto.CreatePayOrderRsp{
		Status:    proto.StatusCode_StatusCode_ModuleClose,
		OrderId:   "", // 订单号
		ResultStr: "", // ？
	}
	defer g.send(s, msg.PacketId, rsp)
}
