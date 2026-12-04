package db

import (
	"errors"
	"gorm.io/gorm/clause"
	"slices"
	"time"

	"gorm.io/gorm"
)

// 聊天消息基础结构
type OFChatMsg struct {
	SendTime   int64 `gorm:"not null"`
	Text       string
	Expression uint32
}

// 玩家私聊数据库
type OFChatPrivate struct {
	ID        int64  `gorm:"primary_key;auto_increment"`
	UserID1   uint32 `gorm:"uniqueIndex:user"`
	UserID2   uint32 `gorm:"uniqueIndex:user"`
	Unread1   bool
	Unread2   bool
	IsNewMsg  bool      `gorm:"default:false"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`
}

func (p *OFChatPrivate) GetSubUserID(mainUserId uint32) uint32 {
	if p.UserID1 == mainUserId {
		return p.UserID2
	}
	return p.UserID1
}

func getPrivateIndex(userId1, userId2 uint32) (uint32, uint32) {
	if userId1 > userId2 {
		return userId2, userId1
	}
	return userId1, userId2
}

// 获取私聊目标频道
func GetChatPrivate(userId1, userId2 uint32) (*OFChatPrivate, error) {
	return chatPrivate(db, userId1, userId2)
}

func chatPrivate(tx *gorm.DB, a, b uint32) (*OFChatPrivate, error) {
	if a == 0 || b == 0 || a == b {
		return nil, errors.New("invalid chat participants")
	}
	a, b = getPrivateIndex(a, b)
	var result OFChatPrivate
	query := func() error { return tx.Where("user_id1 = ? AND user_id2 = ?", a, b).Take(&result).Error }
	err := query()
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return &result, err
	}
	if err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&OFChatPrivate{UserID1: a, UserID2: b}).Error; err != nil {
		return nil, err
	}
	return &result, query()
}

func (p *OFChatPrivate) UnreadFor(id uint32) bool {
	if p.UserID1 == id {
		return p.Unread1 || p.IsNewMsg
	}
	if p.UserID2 == id {
		return p.Unread2 || p.IsNewMsg
	}
	return false
}

func (p *OFChatPrivate) unreadColumn(id uint32) string {
	if id == p.UserID1 {
		return "unread1"
	}
	return "unread2"
}

// Carry an old shared unread flag to both sides once. Reading one side may
// only acknowledge that reader's messages.
func (p *OFChatPrivate) setUnread(tx *gorm.DB, id uint32, value bool) error {
	changes := map[string]any{p.unreadColumn(id): value}
	if p.IsNewMsg {
		changes["is_new_msg"] = false
		changes[p.unreadColumn(p.GetSubUserID(id))] = true
	}
	return tx.Model(p).Updates(changes).Error
}

// 获取已创建的全部私聊频道
func GetAllChatPrivate(userId uint32) ([]*OFChatPrivate, error) {
	list := make([]*OFChatPrivate, 0)
	err := db.Where("user_id1 = ? OR user_id2 = ?", userId, userId).
		Find(&list).Error
	return list, err
}

// 私聊记录表
type OFChatPrivateMsg struct {
	ID        int64  `gorm:"primary_key;auto_increment"`
	PrivateID int64  `gorm:"not null;index:chat_private_history"` // 房间号
	UserId    uint32 `gorm:"not null;index:chat_private_history"` // 发送用户
	*OFChatMsg
}

// 获取私聊全部聊天记录
func GetAllChatPrivateMsg(userId1, userId2 uint32) ([]*OFChatPrivateMsg, error) {
	list := make([]*OFChatPrivateMsg, 0)
	err := db.Transaction(func(tx *gorm.DB) error {
		private, err := chatPrivate(tx, userId1, userId2)
		if err != nil {
			return err
		}
		if err = tx.Where("private_id = ?", private.ID).Order("id DESC").Limit(100).Find(&list).Error; err != nil {
			return err
		}
		slices.Reverse(list)
		if private.UnreadFor(userId1) {
			return private.setUnread(tx, userId1, false)
		}
		return nil
	})

	return list, err
}

/*
写入私聊消息
UserId 接收方
Msg 消息内容
*/
func CreateChatPrivateMsg(userId uint32, msg *OFChatPrivateMsg) error {
	err := db.Transaction(func(tx *gorm.DB) error {
		private, err := chatPrivate(tx, msg.UserId, userId)
		if err != nil {
			return err
		}
		msg.PrivateID = private.ID
		if err = tx.Create(msg).Error; err != nil {
			return err
		}
		return private.setUnread(tx, userId, true)
	})
	return err
}

// 系统消息记录表
type OFChatSystemMsg struct {
	ID int64 `gorm:"primary_key;auto_increment;index:system_msg_id"`
	*OFChatMsg
}
