package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) UseItemFriendIntimacy(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.UseItemFriendIntimacyReq)
	rsp := &proto.UseItemFriendIntimacyRsp{Status: proto.StatusCode_StatusCode_BadReq, FriendId: req.FriendId}
	if cached, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	cfg := gdconf.GetItemConfigure(req.ItemId)
	if cfg == nil || proto.EBagItemTag(cfg.NewBagItemTag) != proto.EBagItemTag_EBagItemTag_IntimacyGift || cfg.RelateID <= 0 {
		return
	}
	target, err := g.giftTarget(req.FriendId)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	if target == nil || target.UserId == s.UserId {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
		return
	}
	var archived [2]*db.OFFriend
	var points uint32
	owners := [2]*model.Player{s, target}
	for i, owner := range owners {
		peer := owners[1-i]
		allowed, err := g.privateChatFriend(owner, peer.UserId)
		if err != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return
		}
		if !allowed {
			rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
			return
		}
		edge, err := db.GetFiend(owner.UserId, peer.UserId)
		if err != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return
		}
		if edge == nil {
			old, status := g.capturedFriend(owner, peer.PlayerLabel())
			if old == nil || status != proto.FriendStatus_FriendStatus_Friend {
				rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
				return
			}
			edge = &db.OFFriend{UserId: owner.UserId, FriendId: peer.UserId, Status: status, FriendIntimacy: old.FriendIntimacy, Alias: old.Alias, FriendTag: old.FriendTag, FriendBackground: old.FriendBackground, ImportedRelation: true}
			archived[i] = edge
		}
		points = max(points, edge.FriendIntimacy)
	}
	rsp.Intimacy = points
	cap := model.GiftGlobalLimit("IntimacyMax", 0)
	if points >= cap {
		rsp.Status = proto.StatusCode_StatusCode_FriendIntimacyLimit
		return
	}
	if gdconf.IntimacyLevel(points) < model.GiftGlobalLimit("IntimacyLevelUnLockGift", 1) {
		rsp.Status = proto.StatusCode_StatusCode_FriendIntimacyNotEnough
		return
	}
	now := time.Now()
	updated := points + min(cap-points, uint32(cfg.RelateID))
	changes, status := s.GiveIntimacyItem(target.UserId, req.ItemId, points, updated, archived, now)
	rsp.Status = status
	if status == 1 {
		rsp.Intimacy = updated
		s.RememberLifeAction(msg.PacketId, req, rsp)
		g.notifyCommittedRewards(s, changes)
		g.send(s, 0, &proto.IntimacyGiftDayCountNotice{Status: 1, Count: s.IntimacyGiftsToday(now)})
	}
}
