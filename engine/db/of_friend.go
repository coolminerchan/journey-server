package db

import (
	"errors"
	"gucooing/lolo/protocol/proto"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 好友配置表
type OFFriendInfo struct {
	UserId    uint32    `gorm:"primary_key;not null;index"` // 用户id
	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`
}

// 好友关系表
type OFFriend struct {
	ImportedRelation bool               `gorm:"default:false"`
	CreatedAt        time.Time          `gorm:"autoCreateTime"`
	UpdatedAt        time.Time          `gorm:"autoUpdateTime"`
	UserId           uint32             `gorm:"primary_key;not null;uniqueIndex:friend"` // 用户id
	FriendId         uint32             `gorm:"primary_key;not null;uniqueIndex:friend"` // 好友id / 被申请好友的id
	Status           proto.FriendStatus `gorm:"default:0"`                               // 好友关系
	Alias            string             `gorm:"default:''"`                              // 别名
	FriendTag        uint32             `gorm:"default:0"`                               // 好友标签
	FriendIntimacy   uint32             `gorm:"default:0"`                               // 亲密度
	FriendBackground uint32             `gorm:"default:0"`                               // 好友背景
}

// 获取向目标玩家申请好友列表
func GetAllFriendApply(userId uint32) ([]*OFFriend, error) {
	list := make([]*OFFriend, 0)
	err := db.Where("friend_id = ? AND status = ?", userId, proto.FriendStatus_FriendStatus_Apply).Find(&list).Error
	return list, err
}

// 获取目标玩家申请了那些好友列表
func GetAllFriendSenderApply(userId uint32) ([]*OFFriend, error) {
	list := make([]*OFFriend, 0)
	err := db.Where("user_id = ? AND status = ?", userId, proto.FriendStatus_FriendStatus_Apply).Find(&list).Error
	return list, err
}

// 获取玩家对应好友关系玩家列表
func GetAllFriendByStatus(userId uint32, status proto.FriendStatus) ([]*OFFriend, error) {
	list := make([]*OFFriend, 0)
	err := db.Where("user_id = ? AND status = ?", userId, status).Find(&list).Error
	return list, err
}

func GetIsFriendApply(sender, recipient uint32) (int64, error) {
	var count int64
	err := db.Model(&OFFriend{}).Where("user_id=? AND friend_id=? AND status=?", sender, recipient, proto.FriendStatus_FriendStatus_Apply).Count(&count).Error
	return count, err
}

func CreateFriendApply(sender, recipient uint32) error {
	return db.Create(&OFFriend{UserId: sender, FriendId: recipient, Status: proto.FriendStatus_FriendStatus_Apply}).Error
}

// ApplyFriend records the request even when the recipient is offline. Only a
// pending request in the opposite direction constitutes reciprocal consent.
func ApplyFriend(sender, recipient uint32) (proto.StatusCode, proto.FriendHandleType, error) {
	status := proto.StatusCode_StatusCode_Ok
	notice := proto.FriendHandleType_FriendHandleType_Apply
	err := db.Transaction(func(tx *gorm.DB) error {
		var registered int64
		if err := tx.Model(&OFGameBasic{}).Where("user_id = ?", recipient).Count(&registered).Error; err != nil {
			return err
		}
		if registered == 0 {
			status = proto.StatusCode_StatusCode_FriendNotExist
			return nil
		}
		blocked, err := friendPairBlocked(tx, sender, recipient)
		if err != nil {
			return err
		}
		if blocked {
			status = proto.StatusCode_StatusCode_FriendBlack
			return nil
		}

		var rows []OFFriend
		if err := tx.Where("(user_id=? AND friend_id=?) OR (user_id=? AND friend_id=?)", sender, recipient, recipient, sender).Find(&rows).Error; err != nil {
			return err
		}
		var outgoing, incoming proto.FriendStatus
		for _, row := range rows {
			if row.UserId == sender {
				outgoing = row.Status
			} else {
				incoming = row.Status
			}
		}
		switch {
		case outgoing == proto.FriendStatus_FriendStatus_Friend:
			status = proto.StatusCode_StatusCode_FriendExist
		case incoming == proto.FriendStatus_FriendStatus_Apply:
			notice = proto.FriendHandleType_FriendHandleType_Add
			return acceptFriendPair(tx, sender, recipient)
		case outgoing == proto.FriendStatus_FriendStatus_Apply:
			status = proto.StatusCode_StatusCode_FriendApplyExist
		default:
			return saveFriendStatus(tx, sender, recipient, proto.FriendStatus_FriendStatus_Apply)
		}
		return nil
	})
	if err != nil {
		status = proto.StatusCode_StatusCode_SysErr
	}
	return status, notice, err
}

func saveFriendStatus(tx *gorm.DB, user, friend uint32, status proto.FriendStatus) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "friend_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"status", "updated_at"}),
	}).Create(&OFFriend{UserId: user, FriendId: friend, Status: status}).Error
}

func acceptFriendPair(tx *gorm.DB, recipient, sender uint32) error {
	if err := saveFriendStatus(tx, sender, recipient, proto.FriendStatus_FriendStatus_Friend); err != nil {
		return err
	}
	return saveFriendStatus(tx, recipient, sender, proto.FriendStatus_FriendStatus_Friend)
}

func FriendHandleApply(recipientId, requestUserId uint32, isAgree bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var request OFFriend
		err := tx.Where("user_id = ? AND friend_id = ? AND status = ?", requestUserId, recipientId, proto.FriendStatus_FriendStatus_Apply).First(&request).Error
		if err != nil {
			return err
		}
		if !isAgree {
			return tx.Delete(&request).Error
		}
		blocked, err := friendPairBlocked(tx, recipientId, requestUserId)
		if err != nil {
			return err
		}
		if blocked {
			return errors.New("friendship is blocked")
		}
		return acceptFriendPair(tx, recipientId, requestUserId)
	})
}

// 获取目标玩家的全部好友
func GetAllFiend(userId uint32) ([]*OFFriend, error) {
	list := make([]*OFFriend, 0)
	err := db.Where("user_id = ? AND status = ?", userId, proto.FriendStatus_FriendStatus_Friend).Find(&list).Error
	return list, err
}

// 判断是否存在好友关系
func GetIsFiend(userId, friendId uint32) (int64, error) {
	var count int64
	err := db.Model(&OFFriend{}).
		Where("user_id = ? AND friend_id = ? AND status = ?", userId, friendId, proto.FriendStatus_FriendStatus_Friend).
		Count(&count).Error
	return count, err
}

// 尝试获取可能存在的好友关系
func GetFiend(userId, friendId uint32) (*OFFriend, error) {
	off := &OFFriend{}
	err := db.Where("user_id = ? AND friend_id = ? AND status = ?", userId, friendId, proto.FriendStatus_FriendStatus_Friend).
		First(&off).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return off, err
}

// 单向更新好友关系
func UpOFFriend(userId, friendId uint32, fx func(off *OFFriend) bool) error {
	off, err := GetFiend(userId, friendId)
	if err != nil {
		return err
	}
	if !fx(off) {
		return nil
	}
	if err = db.Save(off).Error; err != nil {
		return err
	}
	return nil
}

// 删除好友关系
func DelFiend(userId, friendId uint32) error {
	return deleteFriendPair(db, userId, friendId)
}

func deleteFriendPair(tx *gorm.DB, a, b uint32) error {
	return tx.Where("(user_id = ? AND friend_id = ?) OR (user_id = ? AND friend_id = ?)", a, b, b, a).Delete(&OFFriend{}).Error
}

// 好友黑名单表
type OFFriendBlack struct {
	UserId    uint32    `gorm:"primary_key;not null;uniqueIndex:black"`
	BlackId   uint32    `gorm:"primary_key;not null;uniqueIndex:black"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`
}

// 拉黑玩家
func CreateFriendBlack(userId, blackId uint32, isRemove bool) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&OFFriendBlack{
			UserId:  userId,
			BlackId: blackId,
		}).Error; err != nil {
			return err
		}
		if isRemove {
			return deleteFriendPair(tx, userId, blackId)
		}
		return tx.Model(&OFFriend{}).Where("user_id = ? AND friend_id = ?", userId, blackId).Update("status", proto.FriendStatus_FriendStatus_Black).Error
	})
}

func FriendPairBlocked(a, b uint32) (bool, error) {
	return friendPairBlocked(db, a, b)
}

func friendPairBlocked(tx *gorm.DB, a, b uint32) (bool, error) {
	var n int64
	err := tx.Model(&OFFriendBlack{}).Where("(user_id=? AND black_id=?) OR (user_id=? AND black_id=?)", a, b, b, a).Count(&n).Error
	if err != nil || n != 0 {
		return n != 0, err
	}
	// Some restored lists store the block as a relationship status.
	err = tx.Model(&OFFriend{}).Where("status=? AND ((user_id=? AND friend_id=?) OR (user_id=? AND friend_id=?))", proto.FriendStatus_FriendStatus_Black, a, b, b, a).Count(&n).Error
	return n != 0, err
}

// 获取全部被拉黑的玩家
func GetAllFriendBlack(userId uint32) ([]*OFFriendBlack, error) {
	list := make([]*OFFriendBlack, 0)
	err := db.Where("user_id = ?", userId).Find(&list).Error
	return list, err
}

/*
判断玩家是否被目标玩家拉黑
userId - 玩家
friendId - 目标玩家
*/
func IsUserBlack(userId uint32, blackId uint32) (bool, error) {
	var count int64
	err := db.Model(&OFFriendBlack{}).Where("user_id = ? AND black_id = ?", userId, blackId).Count(&count).Error
	return count > 0, err
}
