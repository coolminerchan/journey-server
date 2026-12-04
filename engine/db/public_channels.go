package db

import (
	"errors"
	"gorm.io/gorm"
	"time"
)

// Numeric public labels and account-owned channel storage IDs are distinct
// namespaces. This new small registry never rewrites old home/chat/game rows.
type OFPublicChannelNamespace struct {
	PublicLabel uint32 `gorm:"primaryKey;autoIncrement:false"`
	StorageID   uint32 `gorm:"uniqueIndex;not null"`
	CreatedAt   time.Time
}

func (OFPublicChannelNamespace) TableName() string { return "of_public_channel_namespace" }

const PublicChannelStorageStart uint32 = 1000000000
const PublicChannelStorageEnd uint32 = 1499999999 // below the existing archive range
func PublicChannelLabel(storage uint32) (uint32, bool, error) {
	if storage < PublicChannelStorageStart || storage > PublicChannelStorageEnd {
		return 0, false, nil
	}
	if db == nil {
		return 0, false, errors.New("channel registry database unavailable")
	}
	var row OFPublicChannelNamespace
	e := db.Where("storage_id = ?", storage).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return 0, false, nil
	}
	if e != nil {
		return 0, false, e
	}
	if row.PublicLabel <= 99999 || row.PublicLabel > 2147483647 {
		return 0, false, errors.New("invalid public channel registry")
	}
	return row.PublicLabel, true, nil
}
func PublicChannelStorage(label uint32) (uint32, error) {
	if label == 0 || label > 2147483647 {
		return 0, errors.New("public channel label outside supported client range")
	}
	if label <= 99999 {
		return label, nil
	}
	if db == nil {
		return 0, errors.New("channel registry database unavailable")
	}
	var slot uint32
	e := db.Transaction(func(tx *gorm.DB) error {
		var row OFPublicChannelNamespace
		err := tx.Where("public_label = ?", label).Take(&row).Error
		if err == nil {
			if row.StorageID < PublicChannelStorageStart || row.StorageID > PublicChannelStorageEnd {
				return errors.New("invalid public channel storage")
			}
			slot = row.StorageID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var last OFPublicChannelNamespace
		err = tx.Order("storage_id DESC").Limit(1).Take(&last).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		candidate := PublicChannelStorageStart
		if err == nil {
			if last.StorageID < PublicChannelStorageStart || last.StorageID > PublicChannelStorageEnd {
				return errors.New("invalid last public channel storage")
			}
			if last.StorageID == PublicChannelStorageEnd {
				return errors.New("public channel storage range exhausted")
			}
			candidate = last.StorageID + 1
		}
		for ; candidate <= PublicChannelStorageEnd; candidate++ {
			var count int64
			if err = tx.Model(&OFUser{}).Where("user_id = ?", candidate).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				continue
			}
			row = OFPublicChannelNamespace{PublicLabel: label, StorageID: candidate}
			if err = tx.Create(&row).Error; err != nil {
				return err
			}
			slot = candidate
			return nil
		}
		return errors.New("public channel storage range exhausted")
	})
	return slot, e
}
