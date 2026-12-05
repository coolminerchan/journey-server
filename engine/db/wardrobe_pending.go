package db

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Read both the queue and the saved wardrobe from one database snapshot.
func WardrobeGrantState(uid uint32) (GzipBin, bool, error) {
	var game OFGame
	var queued int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var owner OFUser
		if err := tx.Select("user_id").Where("sdk_uid = ?", uid).Take(&owner).Error; err != nil {
			return err
		}
		if err := tx.Model(&OFWardrobePending{}).Where("user_id = ?", owner.UserId).Count(&queued).Error; err != nil {
			return err
		}
		err := tx.Select("bin_data").Where("user_id = ?", owner.UserId).Take(&game).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	})
	return game.BinData, queued != 0, err
}

// Rows survive restarts and contain no copy of the player save.
type OFWardrobePending struct {
	UserID uint32 `gorm:"primaryKey;autoIncrement:false"`
}

func QueueWardrobeGrants() (int, error) {
	var count int
	err := db.Transaction(func(tx *gorm.DB) error {
		owners, err := broadcastOwners(tx, 0)
		if err != nil {
			return err
		}
		rows := make([]OFWardrobePending, 0, len(owners))
		for _, owner := range owners {
			rows = append(rows, OFWardrobePending{UserID: owner.UserId})
		}
		count = len(rows)
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 400).Error
	})
	return count, err
}

func PendingWardrobePlayers() ([]uint32, error) {
	var ids []uint32
	err := db.Model(&OFWardrobePending{}).Pluck("user_id", &ids).Error
	return ids, err
}

func FinishWardrobeGrant(user uint32) error {
	return db.Where("user_id = ?", user).Delete(&OFWardrobePending{}).Error
}
