package db

import (
	"errors"
	"gorm.io/gorm"
	"gucooing/lolo/protocol/proto"
)

// 抽卡历史记录
type OFGachaRecord struct {
	ID        int64  `gorm:"primary_key;AUTO_INCREMENT;index:gacha_history_order,priority:3,sort:desc"`
	GachaId   uint32 `gorm:"not null;index:gacha_user_id;index:gacha_history_order,priority:4"`
	UserID    uint32 `gorm:"not null;index:gacha_user_id;index:gacha_history_order,priority:1"`
	ItemId    uint32 `gorm:"not null"`
	GachaTime int64  `gorm:"not null;index:gacha_history_order,priority:2,sort:desc"`
}

func (r OFGachaRecord) PlayerGachaRecord() *proto.PlayerGachaRecord {
	return &proto.PlayerGachaRecord{
		GachaId:   r.GachaId,
		ItemId:    r.ItemId,
		GachaTime: r.GachaTime,
	}
}

// 批量写入抽卡记录
func CreateGachaRecords(list []*OFGachaRecord) error {
	return db.Create(&list).Error
}

// 批量拉取抽卡记录
func GetGachaRecords(userId, gachaId, page uint32) ([]*OFGachaRecord, uint32, error) {
	var list []*OFGachaRecord
	all := db.Model(&OFGachaRecord{}).Where("gacha_id = ? AND user_id = ?", gachaId, userId)
	var totalPage int64
	err := all.Count(&totalPage).Error
	if err != nil {
		return nil, 0, err
	}
	totalPage = (totalPage + 4) / 5
	err = all.
		Order("id DESC").
		Limit(5).
		Offset(int((page - 1) * 5)).
		Find(&list).Error
	return list, uint32(totalPage), err
}

func CommitRewardSnapshot(user uint32, raw []byte, records []*OFGachaRecord) error {
	if db == nil || user == 0 || len(raw) == 0 {
		return errors.New("reward snapshot database unavailable")
	}
	return PersistAndWait(user, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if e := savePlayerBlob(tx, &OFGame{UserId: user, BinData: GzipBin(raw)}); e != nil {
				return e
			}
			if len(records) > 0 {
				return tx.Create(&records).Error
			}
			return nil
		})
	})
}
