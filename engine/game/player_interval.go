package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"sort"
	"strconv"
	"time"
)

func (g *Game) intervalInfo(owner *model.Player, row *model.IntervalState) *proto.IntervalInfo {
	info := &proto.IntervalInfo{IntervalId: row.ID, FinishTime: row.Finish, PlayerId: owner.UserId, CreateTime: row.Created}
	ids := []uint32{owner.UserId}
	for id := range row.Members {
		if id != owner.UserId {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		member := &proto.FriendIntervalInfo{PlayerId: id}
		if basic, ok := db.GetGameBasic(id); ok {
			member.NickName = basic.NickName
			member.Head = basic.Head
		}
		if id == owner.UserId {
			member.JoinTime = row.Started
			member.IsReward = row.OwnerClaimed
		} else if v := row.Members[id]; v != nil {
			member.JoinTime = v.Joined
			member.IsReward = v.Claimed
		}
		info.Member = append(info.Member, member)
	}
	return info
}
func (g *Game) SelfIntervalInit(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.SelfIntervalInitRsp{Status: 1}
	if row := s.CurrentIntervalState(); row != nil && (time.Now().UnixMilli() < row.Expires || row.Started > 0 && !row.OwnerClaimed) {
		rsp.IntervalId = row.ID
		rsp.EndTime = row.Expires
		rsp.IsStart = row.Started > 0
		rsp.Interval = g.intervalInfo(s, row)
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) intervalChange(owner *model.Player, row *model.IntervalState) {
	if row == nil {
		return
	}
	notice := &proto.IntervalChangeNotice{Status: 1, PlayerId: owner.UserId, IntervalId: row.ID, FinishTime: row.Finish}
	if owner.Online {
		g.send(owner, 0, notice)
	}
	for id := range row.Members {
		if p := g.GetUser(id); p != nil && p.Online {
			g.send(p, 0, notice)
		}
	}
}
func (g *Game) IntervalStart(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.IntervalStartRsp{}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.IntervalStartAt(time.Now())
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		if row := s.CurrentIntervalState(); row != nil {
			rsp.ExploreId = row.ID
			rsp.FinishTime = row.Finish
		}
	})
	if rsp.Status == 1 {
		g.intervalChange(s, s.CurrentIntervalState())
	}
}
func (g *Game) IntervalQuick(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.IntervalQuickRsp{}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.IntervalQuickAt(time.Now())
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		if row := s.CurrentIntervalState(); row != nil {
			rsp.ExploreId = row.ID
			rsp.FinishTime = row.Finish
		}
	})
	if rsp.Status == 1 {
		g.intervalChange(s, s.CurrentIntervalState())
	}
}
func (g *Game) IntervalJoin(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.IntervalJoinReq)
	rsp := &proto.IntervalJoinRsp{Status: proto.StatusCode_StatusCode_BadReq}
	owner, e := g.giftTarget(req.FriendId)
	if e != nil || owner == nil || owner.UserId == s.UserId {
		g.send(s, msg.PacketId, rsp)
		return
	}
	if allowed, e := g.privateChatFriend(s, owner.UserId); e != nil || !allowed {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
		g.send(s, msg.PacketId, rsp)
		return
	}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		changed, status := s.IntervalJoinAt(owner, req.IntervalParam, time.Now())
		return nil, changed, status
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.FriendId = strconv.FormatUint(uint64(owner.UserId), 10)
		if row := owner.IntervalStateByParam(req.IntervalParam); row != nil {
			rsp.ExploreId = row.ID
			rsp.FinishTime = row.Finish
		}
	})
	if rsp.Status == 1 {
		g.intervalChange(owner, owner.IntervalStateByParam(req.IntervalParam))
	}
}
func (g *Game) IntervalReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.IntervalRewardReq)
	rsp := &proto.IntervalRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	owner := s
	if req.FriendId != 0 && req.FriendId != s.UserId && req.FriendId != s.PlayerLabel() {
		var e error
		owner, e = g.giftTarget(req.FriendId)
		if e != nil || owner == nil {
			g.send(s, msg.PacketId, rsp)
			return
		}
	}
	if owner != s {
		if allowed, e := g.privateChatFriend(s, owner.UserId); e != nil || !allowed {
			rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
			g.send(s, msg.PacketId, rsp)
			return
		}
	}
	param := req.IntervalParam
	if param == "" && owner == s {
		if current := owner.CurrentIntervalState(); current != nil {
			param = strconv.FormatInt(current.Created, 10)
		}
	}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if owner == s {
			return s.IntervalOwnerRewardAt(param, time.Now())
		}
		return s.IntervalMemberRewardAt(owner, param, time.Now())
	}, func(items []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.FriendId = owner.UserId
		rsp.Rewards = items
		if row := owner.IntervalStateByParam(param); row != nil {
			rsp.ExploreId = row.ID
		}
	})
}
func (g *Game) FriendIntervalInit(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.FriendIntervalInitRsp{Status: 1}
	friends := &proto.FriendRsp{Status: 1}
	rows, e := db.GetAllFiend(s.UserId)
	if e != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		g.send(s, msg.PacketId, rsp)
		return
	}
	for _, row := range rows {
		if v := g.GetFriendBriefInfo(row.FriendId, row); v != nil {
			friends.Info = append(friends.Info, v)
		}
	}
	g.appendCapturedFriends(s, proto.FriendListType_FriendListType_Friend, friends)
	seen := map[uint32]bool{}
	for _, friend := range friends.Info {
		if friend == nil || friend.Info == nil {
			continue
		}
		owner, e := g.giftTarget(friend.Info.PlayerId)
		if e != nil || owner == nil || owner.UserId == s.UserId || seen[owner.UserId] {
			continue
		}
		seen[owner.UserId] = true
		if allowed, e := g.privateChatFriend(s, owner.UserId); e != nil || !allowed {
			continue
		}
		now := time.Now().UnixMilli()
		if row := owner.CurrentIntervalState(); row != nil && row.Started > 0 && row.Finish > now && !row.OwnerClaimed && row.Members[s.UserId] == nil && len(row.Members) < 16 {
			rsp.FriendInfos = append(rsp.FriendInfos, g.intervalInfo(owner, row))
		}
		for _, row := range owner.Intervals {
			if row != nil && row.Members[s.UserId] != nil && !row.Members[s.UserId].Claimed && row.Started > 0 {
				rsp.JoinInfos = append(rsp.JoinInfos, g.intervalInfo(owner, row))
			}
		}
	}
	for _, rows := range [][]*proto.IntervalInfo{rsp.FriendInfos, rsp.JoinInfos} {
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].PlayerId != rows[j].PlayerId {
				return rows[i].PlayerId < rows[j].PlayerId
			}
			return rows[i].CreateTime < rows[j].CreateTime
		})
	}
	g.send(s, msg.PacketId, rsp)
}
