package model

import (
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"sort"
)

type ChatModel struct {
	UnLockExpression map[uint32]*ItemBaseInfo `json:"unLockExpression,omitempty"` // 已解锁的表情
}

func DefaultChatModel() *ChatModel {
	info := &ChatModel{
		UnLockExpression: make(map[uint32]*ItemBaseInfo),
	}
	return info
}

func (s *Player) GetChatModel() *ChatModel {
	if s.Chat == nil {
		s.Chat = DefaultChatModel()
	}
	return s.Chat
}

func (c *ChatModel) GetUnLockExpression() []uint32 {
	known := map[uint32]bool{}
	for _, v := range c.UnLockExpression {
		if v != nil {
			if row := gdconf.GetChatEmotionMap()[int32(v.ItemId)]; row != nil && (row.IsShow || row.AchieveConditionID > 0) {
				known[v.ItemId] = true
			}
		}
	}
	// Authorized instance rule: default grants require a verified sprite member
	// or the real text-emote renderer's nonempty StringChat binding.
	// IsShow=false is unlock-gated, not globally disabled, when a configured
	// achievement condition exists. This is a local rule, not captured history.
	{
		for id, row := range gdconf.GetChatEmotionMap() {
			if (row.IsShow || row.AchieveConditionID > 0) && id > 0 && gdconf.DefaultChatEmotionAllowed(uint32(id)) {
				known[uint32(id)] = true
			}
		}
	}
	list := make([]uint32, 0, len(known))
	for id := range known {
		list = append(list, id)
	}
	sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
	return list
}

func (c *ChatModel) AddUnExpression(expression uint32) *ItemBaseInfo {
	if c.UnLockExpression == nil {
		c.UnLockExpression = make(map[uint32]*ItemBaseInfo)
	}
	item, ok := c.UnLockExpression[expression]
	if !ok {
		item = &ItemBaseInfo{
			ItemId:   expression,
			Num:      1,
			ItemType: proto.EBagItemTag_EBagItemTag_Expression,
			PackType: proto.PackType_PackType_Inventory,
		}
		c.UnLockExpression[expression] = item
	}
	return item
}

func (s *Player) GetPrivateChatOffline(private *db.OFChatPrivate) *proto.PrivateChatOffline {
	userId := private.GetSubUserID(s.UserId)
	basic, ok := db.GetGameBasic(userId)
	if !ok {
		log.Game.Warnf("UserId:%v func GetPrivateChatOffline 玩家不存在", userId)
		return nil
	}
	return &proto.PrivateChatOffline{
		PlayerId:    basic.UserId,
		Name:        basic.NickName,
		Head:        basic.Head,
		IsNewMsg:    private.UnreadFor(s.UserId),
		AvatarFrame: basic.AvatarFrame,
	}
}

func GetUserChatMsgData(chatMsg *db.OFChatMsg, userId uint32) *proto.ChatMsgData {
	basic, ok := db.GetGameBasic(userId)
	if !ok {
		log.Game.Warnf("UserId:%v func GetUserChatMsgData 玩家不存在", userId)
		return nil
	}
	return &proto.ChatMsgData{
		PlayerId:    basic.UserId,
		Head:        basic.Head,
		Badge:       basic.Head,
		Name:        basic.NickName,
		Text:        chatMsg.Text,
		Expression:  chatMsg.Expression,
		SendTime:    chatMsg.SendTime,
		AvatarFrame: basic.AvatarFrame,
	}
}
