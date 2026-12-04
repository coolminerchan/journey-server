package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"

	"strconv"
	"strings"
)

func (g *Game) Friend(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FriendReq)
	rsp := &proto.FriendRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Info:   make([]*proto.FriendBriefInfo, 0),
	}
	defer g.send(s, msg.PacketId, rsp)

	var friendStatus proto.FriendStatus
	switch req.Type {
	case proto.FriendListType_FriendListType_None:
		friendStatus = proto.FriendStatus_FriendStatus_None
	case proto.FriendListType_FriendListType_Apply:
		friendStatus = proto.FriendStatus_FriendStatus_Apply
	case proto.FriendListType_FriendListType_Friend:
		friendStatus = proto.FriendStatus_FriendStatus_Friend
		// 添加bot
		g.botCache.Range(func(_ uint32, bot BotInterface) bool {
			alg.AddList(&rsp.Info, bot.GetBotInfo().GetFriendBriefInfo())
			return true
		})
	case proto.FriendListType_FriendListType_Black:
		friendStatus = proto.FriendStatus_FriendStatus_Black
	}

	var friendList []*db.OFFriend
	var err error
	if friendStatus == proto.FriendStatus_FriendStatus_Apply {
		friendList, err = db.GetAllFriendApply(s.UserId)
	} else {
		friendList, err = db.GetAllFriendByStatus(s.UserId, friendStatus)
	}
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		rsp.Info = nil
		log.Game.Warnf("UserId:%v func db.GetAllFriendByStatus:%v", s.UserId, err)
		return
	}
	for _, v := range friendList {
		friendId := v.FriendId
		if friendStatus == proto.FriendStatus_FriendStatus_Apply {
			friendId = v.UserId
		}
		alg.AddList(&rsp.Info, g.GetFriendBriefInfo(friendId, v))
	}
	g.appendCapturedFriends(s, req.Type, rsp)
}

func (g *Game) FriendAdd(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FriendAddReq)
	rsp := &proto.FriendAddRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	if req.PlayerId == 0 || req.PlayerId == s.UserId {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	// Either player's block prevents new applications.
	if ok, err := db.FriendPairBlocked(s.UserId, req.PlayerId); err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		log.Game.Warnf("UserId:%v db.IsUserBlack:%v", s.UserId, err)
		return
	} else if ok {
		rsp.Status = proto.StatusCode_StatusCode_FriendBlack
		return
	}
	// 判断是否存在好友关系
	if conn, err := db.GetIsFiend(s.UserId, req.PlayerId); err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		log.Game.Warnf("UserId:%v db.GetIsFiend:%v", s.UserId, err)
		return
	} else if conn != 0 {
		rsp.Status = proto.StatusCode_StatusCode_FriendAddFail
		return
	}
	// 判断是否已经申请
	if conn, err := db.GetIsFriendApply(req.PlayerId, s.UserId); err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		log.Game.Warnf("UserId:%v db.GetIsFriendApply:%v", s.UserId, err)
		return
	} else if conn != 0 {
		// 直接同意好友申请
		err = db.FriendHandleApply(s.UserId, req.PlayerId, true)
		if err != nil {
			rsp.Status = proto.StatusCode_StatusCode_FriendAddFail
			log.Game.Warnf("UserId:%v db.FriendHandleApply:%v", s.UserId, err)
			return
		}
		if friend := g.GetUser(req.PlayerId); friend != nil {
			g.send(friend, 0, &proto.FriendHandleNotice{
				Status:         proto.StatusCode_StatusCode_Ok,
				Type:           proto.FriendHandleType_FriendHandleType_Add,
				TargetPlayerId: s.UserId,
			})
		}
		return
	}
	// 都没有就写入申请请求
	err := db.CreateFriendApply(s.UserId, req.PlayerId)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_FriendAddFail
		log.Game.Warnf("UserId:%v db.CreateFriendApply:%v", s.UserId, err)
		return
	}
	// 如果在线通知对方
	if friend := g.GetUser(req.PlayerId); friend != nil {
		g.send(friend, 0, &proto.FriendHandleNotice{
			Status:         proto.StatusCode_StatusCode_Ok,
			Type:           proto.FriendHandleType_FriendHandleType_Apply,
			TargetPlayerId: s.UserId,
		})
	}
}

func (g *Game) FriendHandle(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FriendHandleReq)
	rsp := &proto.FriendHandleRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	err := db.FriendHandleApply(s.UserId, req.PlayerId, req.IsAgree)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotApply
		log.Game.Warnf("UserId:%v func db.FriendHandleApply:%v", s.UserId, err)
		return
	}
	// 如果在线通知对方
	if friend := g.GetUser(req.PlayerId); friend != nil && req.IsAgree {
		g.send(friend, 0, &proto.FriendHandleNotice{
			Status:         proto.StatusCode_StatusCode_Ok,
			Type:           proto.FriendHandleType_FriendHandleType_Add,
			TargetPlayerId: s.UserId,
		})
	}
}

func (g *Game) FriendDel(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FriendDelReq)
	rsp := &proto.FriendDelRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	contact, _ := g.capturedFriend(s, req.PlayerId)
	id := g.resolvePlayerLabel(req.PlayerId)
	if contact != nil && db.RestoredUserID(contact.Info.PlayerLabel) == 0 {
		setCapturedFriendStatus(s, contact.Info.PlayerLabel, proto.FriendStatus_FriendStatus_None)
		return
	}

	// 直接删除好友关系
	err := db.DelFiend(s.UserId, id)
	if err != nil {
		log.Game.Warnf("UserId:%v db.DelFiend:%v", s.UserId, err)
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	if contact != nil {
		setCapturedFriendStatus(s, contact.Info.PlayerLabel, proto.FriendStatus_FriendStatus_None)
	}
	// 如果在线通知对方
	if friend := g.GetUser(id); friend != nil {
		g.send(friend, 0, &proto.FriendHandleNotice{
			Status:         proto.StatusCode_StatusCode_Ok,
			Type:           proto.FriendHandleType_FriendHandleType_Del,
			TargetPlayerId: s.UserId,
		})
	}
}

func (g *Game) FriendBlack(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FriendBlackReq)
	rsp := &proto.FriendBlackRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	contact, _ := g.capturedFriend(s, req.PlayerId)
	id := g.resolvePlayerLabel(req.PlayerId)
	if contact != nil && db.RestoredUserID(contact.Info.PlayerLabel) == 0 {
		setCapturedFriendStatus(s, contact.Info.PlayerLabel, proto.FriendStatus_FriendStatus_Black)
		return
	}

	err := db.CreateFriendBlack(s.UserId, id, req.IsRemove)
	if err != nil {
		log.Game.Warnf("UserId:%v db.CreateFriendBlack:%v", s.UserId, err)
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	if contact != nil {
		setCapturedFriendStatus(s, contact.Info.PlayerLabel, proto.FriendStatus_FriendStatus_Black)
	}
}

func (g *Game) OtherPlayerInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OtherPlayerInfoReq)
	rsp := &proto.OtherPlayerInfoRsp{
		Status:           proto.StatusCode_StatusCode_Ok,
		OtherInfo:        nil,
		FriendStatus:     0,
		Alias:            "",
		FriendTag:        0,
		FriendIntimacy:   0,
		FriendBackground: 0,
	}
	defer g.send(s, msg.PacketId, rsp)
	if contact, status := g.capturedFriend(s, req.PlayerId); contact != nil {
		rsp.OtherInfo, rsp.FriendStatus = contact.Info, status
		rsp.Alias, rsp.FriendTag = contact.Alias, contact.FriendTag
		rsp.FriendIntimacy, rsp.FriendBackground = contact.FriendIntimacy, contact.FriendBackground
		return
	}
	if archived := model.ArchivedGardenBrief(req.PlayerId); archived != nil {
		rsp.OtherInfo = archived
		return
	}
	// bot 判断
	if bot, ok := g.botCache.Get(req.PlayerId); ok {
		rsp.OtherInfo = bot.GetBotInfo().GetPlayerBriefInfo()
		rsp.FriendStatus = proto.FriendStatus_FriendStatus_Friend
		return
	}
	friend, err := db.GetFiend(s.UserId, req.PlayerId)
	if err != nil {
		log.Game.Warnf("UserId:%v db.GetFiend:%v", s.UserId, err)
		return
	}
	basic, ok := db.GetGameBasic(req.PlayerId)
	if !ok {
		log.Game.Warnf("GetGameBasic:%v func OtherPlayerInfo 玩家不存在", req.PlayerId)
		return
	}
	rsp.OtherInfo = g.PlayerBriefInfo(basic)
	if friend != nil {
		rsp.FriendStatus = friend.Status
		rsp.Alias = friend.Alias
		rsp.FriendTag = friend.FriendTag
		rsp.FriendIntimacy = friend.FriendIntimacy
		rsp.FriendBackground = friend.FriendBackground
	}
}

func (g *Game) FriendSearch(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FriendSearchReq)
	rsp := &proto.FriendSearchRsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		Data:         nil,
		FriendStatus: 0,
	}
	defer g.send(s, msg.PacketId, rsp)
	query := strings.TrimSpace(req.SearchArgs)
	var userId uint32
	if query != "" && strings.Trim(query, "0123456789") == "" {
		n, err := strconv.ParseUint(query, 10, 32)
		if err == nil && n > 0 {
			ref := uint32(n)
			if contact, status := g.capturedFriend(s, ref); contact != nil {
				rsp.Data, rsp.FriendStatus = contact.Info, status
				return
			}
			if archived := model.ArchivedGardenBrief(ref); archived != nil {
				rsp.Data = archived
				return
			}
			userId = g.resolvePlayerLabel(ref)
		}
	} else {
		var err error
		userId, err = db.FindBasicByNickname(query)
		if err != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return
		}
	}
	if userId == 0 {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
		return
	}
	friend, err := db.GetFiend(s.UserId, userId)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
		log.Game.Warnf("UserId:%v db.GetFiend:%v", s.UserId, err)
		return
	}
	basic, ok := db.GetGameBasic(userId)
	if !ok {
		rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
		log.Game.Warnf("GetGameBasic:%v func FriendSearch 玩家不存在", userId)
		return
	}
	rsp.Data = g.PlayerBriefInfo(basic)
	if friend != nil {
		rsp.FriendStatus = friend.Status
	}
}

func (g *Game) SetFriendExtInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SetFriendExtInfoReq)
	rsp := &proto.SetFriendExtInfoRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		PlayerId: req.PlayerId,
		Data:     make([]*proto.SetFriendExtInfoData, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	if contact, status := g.capturedFriend(s, req.PlayerId); contact != nil && status == proto.FriendStatus_FriendStatus_Friend && db.RestoredUserID(contact.Info.PlayerLabel) == 0 {
		for _, set := range req.Data {
			if set.Type != 1 {
				continue
			}
			for _, list := range s.Progress.SocialLists {
				for _, row := range list.Info {
					if row.Info != nil && row.Info.PlayerLabel == contact.Info.PlayerLabel {
						row.Alias = set.Value
					}
				}
			}
			rsp.Data = append(rsp.Data, set)
		}
		return
	}
	err := db.UpOFFriend(s.UserId, req.PlayerId, func(off *db.OFFriend) bool {
		if off == nil {
			return false
		}
		for _, set := range req.Data {
			switch set.Type {
			case 1: // 修改备注
				off.Alias = set.Value
			default:
				log.Game.Warnf("请将本行日志提交给开发人员 SetFriendExtInfo Type:%v", set.Type)
				continue
			}
			alg.AddList(&rsp.Data, set)
		}
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_FriendDaysNotEnough
		log.Game.Warnf("UserId:%v db.UpOFFriend:%v", s.UserId, err)
		return
	}

}
