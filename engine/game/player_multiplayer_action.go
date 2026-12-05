package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

type multiplayerInvitation struct {
	ActionID  uint32
	Login     string
	Channel   *ChannelInfo
	SceneID   uint32
	Expires   int64
	Players   []uint32
	Completed bool
}

func (g *Game) inviteMultiplayerAction(s *model.Player, action uint32, now time.Time) proto.StatusCode {
	c := gdconf.GetLifeUtilityConfig()
	sp := g.getWordInfo().getScenePlayer(s)
	if c == nil || sp == nil || sp.CurScene == nil || sp.channelInfo == nil || sp.NetFreeze {
		return proto.StatusCode_StatusCode_PlayerNotInChannel
	}
	rule, ok := c.Multiplayer[c.ActionMultiplayer[action]]
	if !ok || rule.PlayerNumber < 2 || rule.PlayerNumber > 8 || !slices.Contains(s.ActionUnlockNotice().ActionIdLst, action) {
		return proto.StatusCode_StatusCode_BadReq
	}
	if g.multiplayerActions == nil {
		g.multiplayerActions = map[uint32]*multiplayerInvitation{}
	}
	if invite := g.multiplayerActions[s.UserId]; invite != nil && !invite.Completed && invite.ActionID == action && invite.Login == s.LoginUUID && invite.Channel == sp.channelInfo && invite.SceneID == sp.CurScene.GetSceneId() && invite.Expires > now.Unix() {
		return proto.StatusCode_StatusCode_Ok
	}
	if len(g.multiplayerActions) > 10000 {
		for id, old := range g.multiplayerActions {
			if old.Expires < now.Unix() {
				delete(g.multiplayerActions, id)
			}
		}
	}
	end := now.Unix() + c.MultiplayerTimeout
	g.multiplayerActions[s.UserId] = &multiplayerInvitation{ActionID: action, Login: s.LoginUUID, Channel: sp.channelInfo, SceneID: sp.CurScene.GetSceneId(), Expires: end, Players: []uint32{s.UserId}}
	sp.channelInfo.notify(&proto.SendActionNotice{Status: 1, ActionId: action, FromPlayerId: s.UserId, FromPlayerName: s.NickName, EndTime: end, MultipleNeedCount: uint32(rule.PlayerNumber)})
	sp.channelInfo.notify(&proto.SendMultipleActionNotice{Status: 1, ActionId: action, FromPlayerId: s.UserId, EndTime: end})
	return 1
}
func (g *Game) acceptMultiplayerAction(s *model.Player, req *proto.MultipleActionAcceptReq, now time.Time) proto.StatusCode {
	invitation := g.multiplayerActions[req.FromPlayerId]
	if invitation == nil || invitation.ActionID != req.ActionId || req.FromPlayerId == s.UserId {
		return proto.StatusCode_StatusCode_BadReq
	}
	sender := g.GetUser(req.FromPlayerId)
	target := g.getWordInfo().getScenePlayer(s)
	owner := g.getWordInfo().getScenePlayerByUserId(req.FromPlayerId)
	if sender == nil || !sender.Online || sender.LoginUUID != invitation.Login || target == nil || owner == nil || target.CurScene == nil || owner.CurScene == nil || target.channelInfo != invitation.Channel || owner.channelInfo != invitation.Channel || target.CurScene.GetSceneId() != invitation.SceneID || owner.CurScene.GetSceneId() != invitation.SceneID || now.Unix() >= invitation.Expires {
		return proto.StatusCode_StatusCode_PlayerNotInChannel
	}
	// Native ReqAcceptAction writes only action/from; omitted status decodes 0.
	if req.Status != proto.StatusCode_StatusCode_None && req.Status != proto.StatusCode_StatusCode_Ok {
		return proto.StatusCode_StatusCode_BadReq
	}
	if invitation.Completed {
		if slices.Contains(invitation.Players, s.UserId) {
			return 1
		}
		return proto.StatusCode_StatusCode_BadReq
	}
	cfg := gdconf.GetLifeUtilityConfig()
	rule := cfg.Multiplayer[cfg.ActionMultiplayer[req.ActionId]]
	a, b := owner.CurScene.GetPos(), target.CurScene.GetPos()
	if a == nil || b == nil {
		return proto.StatusCode_StatusCode_BadReq
	}
	if !nearPosition(a, b, cfg.MultiplayerRange) {
		return proto.StatusCode_StatusCode_BadReq
	}
	if rule.IntimacyLimit >= 0 {
		friends, e := g.privateChatFriend(sender, s.UserId)
		if e != nil || !friends {
			return proto.StatusCode_StatusCode_FriendIntimacyLimit
		}
		var intimacy uint32
		if row, e := db.GetFiend(sender.UserId, s.UserId); e == nil && row != nil {
			intimacy = row.FriendIntimacy
		}
		if sender.Progress != nil {
			for _, row := range sender.Progress.SocialLists[uint32(proto.FriendListType_FriendListType_Friend)].GetInfo() {
				if row.GetInfo().GetPlayerLabel() == s.PlayerLabel() {
					intimacy = max(intimacy, row.FriendIntimacy)
				}
			}
		}
		if intimacy < uint32(rule.IntimacyLimit) {
			return proto.StatusCode_StatusCode_FriendIntimacyLimit
		}
	}
	if !slices.Contains(invitation.Players, s.UserId) {
		invitation.Players = append(invitation.Players, s.UserId)
	}
	if len(invitation.Players) >= int(rule.PlayerNumber) {
		invitation.Completed = true
		invitation.Channel.notify(&proto.SendMultipleActionCompleteNotice{Status: 1, ActionId: req.ActionId, FromPlayerId: req.FromPlayerId, ActionPlayerIds: slices.Clone(invitation.Players)})
	}
	return 1
}
func (g *Game) MultipleActionAccept(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MultipleActionAcceptReq)
	rsp := &proto.MultipleActionAcceptRsp{Status: g.acceptMultiplayerAction(s, req, time.Now())}
	g.send(s, msg.PacketId, rsp)
}
