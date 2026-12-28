package game

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) ChatUnLockExpressionNotice(s *model.Player) {
	notice := &proto.ChatUnLockExpressionNotice{
		Status:       proto.StatusCode_StatusCode_Ok,
		ExpressionId: s.GetChatModel().GetUnLockExpression(),
	}
	defer g.send(s, 0, notice)
}

func (g *Game) PrivateChatOfflineNotice(s *model.Player) {
	notice := &proto.PrivateChatOfflineNotice{
		Status:     proto.StatusCode_StatusCode_Ok,
		OfflineMsg: make([]*proto.PrivateChatOffline, 0),
	}
	defer g.send(s, 0, notice)
	privates, err := db.GetAllChatPrivate(s.UserId)
	if err != nil {
		notice.Status = proto.StatusCode_StatusCode_ChatChannelNotExist
		log.Game.Warnf("UserID:%v func db.GetAllChatPrivate err:%v", s.UserId, err)
		return
	}
	for _, private := range privates {
		alg.AddList(&notice.OfflineMsg, s.GetPrivateChatOffline(private))
	}
	// 添加bot
	g.botCache.Range(func(_ uint32, bot BotInterface) bool {
		alg.AddList(&notice.OfflineMsg, bot.GetBotInfo().GetPrivateChatOffline())
		return true
	})
}

func (g *Game) PrivateChatMsgRecord(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PrivateChatMsgRecordReq)
	rsp := &proto.PrivateChatMsgRecordRsp{
		Status:    proto.StatusCode_StatusCode_Ok,
		MsgRecord: make([]*proto.ChatMsgData, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	// bot判断
	if bot, ok := g.botCache.Get(req.TargetPlayerId); ok {
		rsp.MsgRecord = bot.GetBotInfo().MsgRecords(s, bot.GetMsgRecords(s.UserId))
		return
	}
	// 好友判断
	if allowed, err := g.privateChatFriend(s, req.TargetPlayerId); err != nil {
		log.Game.Warnf("UserId:%v privateChatFriend err:%v", s.UserId, err)
		return
	} else if !allowed {
		return
	}
	// 获取聊天内容
	privateMsgs, err := db.GetAllChatPrivateMsg(s.UserId, req.TargetPlayerId)
	if err != nil {
		log.Game.Warnf("UserId:%v db.GetAllChatPrivateMsg err:%v", s.UserId, err)
		return
	}
	for _, privateMsg := range privateMsgs {
		alg.AddList(&rsp.MsgRecord,
			model.GetUserChatMsgData(privateMsg.OFChatMsg, privateMsg.UserId))
	}
}

func (g *Game) ChangeChatChannel(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeChatChannelReq)
	rsp := &proto.ChangeChatChannelRsp{
		Status:    proto.StatusCode_StatusCode_Ok,
		ChannelId: req.ChannelId,
	}
	defer g.send(s, msg.PacketId, rsp)
	chatChannel := g.getChatInfo().getChannelUser(s)
	channel := g.getChatInfo().getChatChannel(req.ChannelId)
	if channel == nil {
		rsp.Status = proto.StatusCode_StatusCode_ChatChannelNotExist
		log.Game.Errorf("UserId:%v ChatChannel:%v 聊天房间不存在chatChannel.channel", s.UserId, req.ChannelId)
		return
	}
	if chatChannel.channel != nil && chatChannel.channel != channel {
		roomEvent(chatChannel.channel.delUserChan, s.UserId, chatChannel.channel.delUser)
	}
	roomEvent(channel.addUserChan, chatChannel, channel.addUser)
}

func (g *Game) SendChatMsg(s *model.Player, msg *alg.GameMsg) {
	var isBot bool
	req := msg.Body.(*proto.SendChatMsgReq)
	rsp := &proto.SendChatMsgRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Text:   req.Text,
	}
	if req.Type == proto.ChatChannelType_ChatChannelType_ChatChannelDefault && req.Expression == 0 {
		fields := strings.Fields(req.Text)
		if len(fields) > 0 && (fields[0] == "/点播" || fields[0] == "/停播" || fields[0] == "/大屏" || fields[0] == "/直播" || fields[0] == "/传送屏幕" || fields[0] == "/排队" || fields[0] == "/下一条") {
			if msg.PacketId != 0 && g.mpReplay(s, msg, &proto.SendChatMsgRsp{Status: proto.StatusCode_StatusCode_BadReq}) {
				return
			}
			rsp.Text = "【广场大屏】" + beachHelp
			if len(req.Text) <= 2048 {
				rsp.Text = "【广场大屏】" + g.plazaChat(s, fields, time.Now())
			}
			if msg.PacketId != 0 {
				s.RememberLifeAction(msg.PacketId, req, rsp)
			}
			g.send(s, msg.PacketId, rsp)
			return
		}
	}
	defer func() {
		if !isBot {
			g.send(s, msg.PacketId, rsp)
		}
	}()
	if req.Type == proto.ChatChannelType_ChatChannelType_ChatChannelDefault && strings.HasPrefix(req.Text, beachPrefix) {
		tag := strings.TrimPrefix(req.Text, beachPrefix)
		if !g.beachPairs.bind(s, tag) {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
		}
		return
	}
	if handled, valid := g.studioPair(s, req.Text); handled {
		if !valid {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
		}
		return
	}
	chatMsg := &db.OFChatMsg{
		SendTime:   time.Now().UnixMilli(),
		Text:       req.Text,
		Expression: req.Expression,
	}
	chatMsgData := model.GetUserChatMsgData(chatMsg, s.UserId)
	emotionSent := func() {
		if req.Expression != 0 && slices.Contains(s.GetChatModel().GetUnLockExpression(), req.Expression) {
			s.RecordActivityEvent(int32(proto.EAchieveCondition_EAchieveCondition_Emotion), req.Expression, 1)
		}
	}
	switch req.Type {
	case proto.ChatChannelType_ChatChannelType_ChatChannelDefault: // 默认消息是房间消息
		scenePlayer := g.getWordInfo().getScenePlayer(s)
		if scenePlayer != nil &&
			scenePlayer.channelInfo != nil &&
			scenePlayer.channelInfo.chatChannel != nil {
			channel := scenePlayer.channelInfo.chatChannel
			if added, err := g.recordChannelChat(s, msg, channel, chatMsg); err != nil {
				rsp.Status = proto.StatusCode_StatusCode_SysErr
				return
			} else if added {
				emotionSent()
				roomEvent(channel.allSendMsgChan, chatMsgData, channel.allSendMsg)
			}
		} else {
			rsp.Status = proto.StatusCode_StatusCode_ChatChannelNotExist
		}
	case proto.ChatChannelType_ChatChannelType_ChatChannelChatRoom: // 聊天房间
		chatChannel := g.getChatInfo().getChannelUser(s)
		if chatChannel.channel == nil {
			rsp.Status = proto.StatusCode_StatusCode_ChatChannelNotExist
			log.Game.Warnf("User:%v 玩家没加入聊天房间", s.UserId)
			return
		}
		if added, err := g.recordChannelChat(s, msg, chatChannel.channel, chatMsg); err != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return
		} else if added {
			emotionSent()
			roomEvent(chatChannel.channel.allSendMsgChan, chatMsgData, chatChannel.channel.allSendMsg)
		}
	case proto.ChatChannelType_ChatChannelType_ChatChannelPrivate: // 私聊
		// bot判断
		bot, ok := g.botCache.Get(req.PlayerId)
		if ok {
			if req.Text == "" {
				return
			}
			isBot = true
			g.send(s, msg.PacketId, rsp)
			bot.Handle(s, req.Text)
			return
		}
		// 好友判断
		if allowed, err := g.privateChatFriend(s, req.PlayerId); err != nil {
			rsp.Status = proto.StatusCode_StatusCode_Fail
			log.Game.Warnf("UserId:%v privateChatFriend err:%v", s.UserId, err)
			return
		} else if !allowed {
			rsp.Status = proto.StatusCode_StatusCode_FriendNotExist
			return
		}
		// 写入数据库
		// Public channel inserts already use their own ingress receipt.
		privateEmotion := req.Expression != 0 && msg.PacketId != 0
		if privateEmotion {
			if cached, replay := s.LifeActionReplay(msg.PacketId, req); replay {
				if previous, ok := cached.(*proto.SendChatMsgRsp); ok {
					rsp = previous
				} else {
					rsp.Status = proto.StatusCode_StatusCode_BadReq
				}
				return
			}
		}
		privateMsg := &db.OFChatPrivateMsg{
			UserId:    s.UserId,
			OFChatMsg: chatMsg,
		}
		if err := db.CreateChatPrivateMsg(req.PlayerId, privateMsg); err != nil {
			rsp.Status = proto.StatusCode_StatusCode_Fail
			log.Game.Warnf("UserId:%v db.CreateChatPrivateMsg err:%v", s.UserId, err)
			return
		}
		// 如果在线就通知过去(在主循环上直接通知,避免 go 起协程碰 live Player 造成竞态)
		emotionSent()
		if privateEmotion {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		if user := g.GetUser(req.PlayerId); user != nil {
			g.ChatPrivateMsgNotice(user, chatMsgData)
		}
	default:
		rsp.Status = proto.StatusCode_StatusCode_ChatChannelNotExist
	}
}

func (g *Game) recordChannelChat(s *model.Player, msg *alg.GameMsg, c *ChatChannel, body *db.OFChatMsg) (bool, error) {
	var ingress uint64
	if msg.PacketId == 0 || s.LoginUUID == "" {
		ingress = msg.EnsureIngressID()
	}
	key := fmt.Sprintf("%d/%s/%d/%d/%d/%d/%d", s.UserId, s.LoginUUID, msg.PacketId, ingress, c.Type, c.sceneId, c.channelId)
	return db.RecordChannelChat(&db.OFChannelChat{Kind: int32(c.Type), SceneID: c.sceneId, ChannelID: c.channelId, UserID: s.UserId, SourceKey: fmt.Sprintf("%x", sha256.Sum256([]byte(key))), OFChatMsg: *body})
}

// 历史消息同步通知
func (g *Game) ChatMsgRecordInitNotice(s *model.Player, msgs []*proto.ChatMsgData, t proto.ChatChannelType) {
	notice := &proto.ChatMsgRecordInitNotice{
		Status: proto.StatusCode_StatusCode_Ok,
		Type:   t,
		Msg:    msgs,
	}
	g.send(s, 0, notice)
}

// 实时消息通知
func (g *Game) ChatPrivateMsgNotice(s *model.Player, msg *proto.ChatMsgData) {
	notice := &proto.ChatMsgNotice{
		Status: proto.StatusCode_StatusCode_Ok,
		Type:   proto.ChatChannelType_ChatChannelType_ChatChannelPrivate,
		Msg:    msg,
	}
	g.send(s, 0, notice)
}
