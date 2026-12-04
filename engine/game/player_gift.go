package game

import (
	"encoding/json"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) giftTarget(reference uint32) (*model.Player, error) {
	id := g.resolvePlayerLabel(reference)
	if id == 0 {
		return nil, nil
	}
	account, e := db.GetOFUserByUserId(id)
	if e != nil || account == nil || account.Ban {
		return nil, e
	}
	if live := g.GetUser(id); live != nil {
		return live, nil
	}
	if e = db.PersistAndWait(id, func() error { return nil }); e != nil {
		return nil, e
	}
	raw, e := db.ReadOFGameBin(id)
	if e != nil || len(raw) == 0 {
		return nil, e
	}
	p := &model.Player{UserId: id}
	if e = json.Unmarshal(raw, p); e != nil {
		return nil, e
	}
	if p.UserId != id {
		return nil, fmt.Errorf("recipient save identity mismatch")
	}
	return p, nil
}
func (g *Game) giftFriendIntimacy(s, target *model.Player) (uint32, bool) {
	allowed, e := g.privateChatFriend(s, target.UserId)
	if e != nil || !allowed {
		return 0, false
	}
	if row, e := db.GetFiend(s.UserId, target.UserId); e == nil && row != nil {
		if !row.ImportedRelation && row.CreatedAt.Add(time.Duration(model.GiftGlobalLimit("CommodityGiftFriendLimitTime", 1))*24*time.Hour).After(time.Now()) {
			return 0, false
		}
		return row.FriendIntimacy, true
	}
	// Captured mutual friendships have no friendship-created timestamp. Keep
	// their observed relation/intimacy; do not fabricate a new add date.
	if row, status := g.capturedFriend(s, target.PlayerLabel()); row != nil && status == proto.FriendStatus_FriendStatus_Friend {
		return row.FriendIntimacy, true
	}
	return 0, false
}
func (g *Game) WishListBuy(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.WishListBuyReq)
	rsp := &proto.WishListBuyRsp{Status: proto.StatusCode_StatusCode_BadReq, PlayerId: req.PlayerId}
	if cached, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	if req.Info == nil {
		return
	}
	target, e := g.giftTarget(req.PlayerId)
	if e != nil || target == nil || target.UserId == s.UserId {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		return
	}
	intimacy, friend := g.giftFriendIntimacy(s, target)
	if !friend {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
		return
	}
	threshold := model.GiftGlobalLimit("CommodityGiftIntimacyLimitNumber", 100)
	for _, row := range gdconf.GetPools(req.Info.PoolId) {
		for _, currency := range row.ShopCurrencyItem {
			if currency.CurrencyID == 108 || currency.CurrencyID == 0 && currency.Price > 0 {
				threshold = max(threshold, model.GiftGlobalLimit("RhombicStoneGiftIntimacyLimitNumber", 1000))
			}
		}
	}
	if intimacy < threshold {
		rsp.Status = proto.StatusCode_StatusCode_FriendIntimacyLimit
		return
	}
	if s.WeekGiftCount(time.Now()) >= model.GiftGlobalLimit("CommodityGiftLimitNumber", 3) {
		rsp.Status = proto.StatusCode_StatusCode_WishListSendLimit
		return
	}
	senderChanged, items, targetChanged, status := s.GiftShopTo(target, req.Info.ShopId, req.Info.GridId, req.Info.PoolId, time.Now())
	rsp.Status = status
	if status != 1 {
		return
	}
	rsp.Info = pb.Clone(req.Info).(*proto.WishListInfo)
	rsp.Info.CreateTime = time.Now().Unix()
	rsp.WeekSendCount = s.WeekGiftCount(time.Now())
	s.RememberLifeAction(msg.PacketId, req, rsp)
	g.notifyCommittedRewards(s, senderChanged)
	if target.Online {
		g.notifyCommittedRewards(target, targetChanged)
		state := target.ShopGridState(req.Info.ShopId, req.Info.GridId, time.Now())
		g.send(target, 0, &proto.PaySendGoodsNotice{Status: 1, ShopId: req.Info.ShopId, Grids: state.ShopGrid(), Items: items, ToPlayerId: target.UserId})
		g.send(target, 0, &proto.WishListBuyNotice{Status: 1, ShopId: req.Info.ShopId, Grids: state.ShopGrid()})
	}
}
func (g *Game) WishListOperate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.WishListOperateReq)
	rsp := &proto.WishListOperateRsp{Status: proto.StatusCode_StatusCode_BadReq, OperateType: req.OperateType, ShopId: req.ShopId, GridId: req.GridId}
	if cached, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	if req.OperateType == proto.WishListOperateType_WishListOperateType_Add && (!s.CanUseReturningRetailGrid(req.ShopId, req.GridId, time.Now()) || !s.CanUseFurnitureRetailGrid(req.ShopId, req.GridId)) {
		return
	}
	_, _, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		found := -1
		for i, row := range p.WishList {
			if row != nil && row.ShopId == req.ShopId && row.GridId == req.GridId {
				found = i
				break
			}
		}
		switch req.OperateType {
		case proto.WishListOperateType_WishListOperateType_Add:
			if found >= 0 {
				return nil, nil, proto.StatusCode_StatusCode_WishListExist
			}
			if len(p.WishList) >= int(model.GiftGlobalLimit("WishListsMaximumNumber", 30)) {
				return nil, nil, proto.StatusCode_StatusCode_WishListLimit
			}
			state := p.ShopGridState(req.ShopId, req.GridId, time.Now())
			if state == nil {
				return nil, nil, proto.StatusCode_StatusCode_WishListShopErr
			}
			if _, ok := p.GiftOffer(req.ShopId, req.GridId, state.PoolID, time.Now()); !ok {
				return nil, nil, proto.StatusCode_StatusCode_WishListShopErr
			}
			rsp.PoolId = state.PoolID
			p.WishList = append(p.WishList, &proto.WishListInfo{ShopId: req.ShopId, GridId: req.GridId, PoolId: state.PoolID, CreateTime: time.Now().Unix()})
		case proto.WishListOperateType_WishListOperateType_Del:
			if found < 0 {
				return nil, nil, proto.StatusCode_StatusCode_WishListNotExist
			}
			p.WishList = append(p.WishList[:found], p.WishList[found+1:]...)
		default:
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		return nil, nil, 1
	})
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
}
func (g *Game) WishListByShopId(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.WishListByShopIdReq)
	rsp := &proto.WishListByShopIdRsp{Status: 1, WeekSendCount: s.WeekGiftCount(time.Now())}
	defer g.send(s, msg.PacketId, rsp)
	grid := gdconf.GetGrid(req.ShopId, req.GridId)
	if grid == nil || !grid.IsGift {
		rsp.Status = proto.StatusCode_StatusCode_WishListShopErr
		return
	}
	friends := &proto.FriendRsp{Status: 1}
	if rows, e := db.GetAllFiend(s.UserId); e == nil {
		for _, row := range rows {
			if brief := g.GetFriendBriefInfo(row.FriendId, row); brief != nil {
				friends.Info = append(friends.Info, brief)
			}
		}
	} else {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	g.appendCapturedFriends(s, proto.FriendListType_FriendListType_Friend, friends)
	seen := map[uint32]bool{}
	for _, row := range friends.Info {
		if row == nil || row.Info == nil {
			continue
		}
		id := g.resolvePlayerLabel(row.Info.PlayerId)
		if id == 0 || id == s.UserId || seen[id] || !db.IsUserExists(id) {
			continue
		}
		seen[id] = true
		target, err := g.giftTarget(row.Info.PlayerId)
		if err != nil || target == nil {
			continue
		}
		for _, wish := range target.WishList {
			if wish != nil && wish.ShopId == req.ShopId && wish.GridId == req.GridId {
				rsp.Info = append(rsp.Info, row)
				break
			}
		}
	}
}
func (g *Game) WishListByFriendId(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.WishListByFriendIdReq)
	rsp := &proto.WishListByFriendIdRsp{Status: proto.StatusCode_StatusCode_PlayerNotFound, PlayerId: req.PlayerId, WeekSendCount: s.WeekGiftCount(time.Now())}
	defer g.send(s, msg.PacketId, rsp)
	target, e := g.giftTarget(req.PlayerId)
	if e != nil || target == nil {
		return
	}
	if target.UserId != s.UserId {
		if allowed, e := g.privateChatFriend(s, target.UserId); e != nil || !allowed {
			rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
			return
		}
	}
	rsp.Status = 1
	for _, row := range target.WishList {
		if row != nil {
			rsp.WishList = append(rsp.WishList, pb.Clone(row).(*proto.WishListInfo))
		}
	}
}
