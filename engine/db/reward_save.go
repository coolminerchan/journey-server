package db

import (
	"bytes"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

// Persist the inventory change in the same transaction as its business receipt.
// OFGame.AfterFind returns decompressed JSON; updates bypass the create hook.
func updateRewardSave(tx *gorm.DB, user uint32, before, after []byte) error {
	var row OFGame
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id=?", user).Take(&row).Error; err != nil {
		return err
	}
	if len(before) == 0 || len(after) == 0 || !bytes.Equal(row.BinData, before) {
		return errors.New("player save changed; refresh and retry")
	}
	r := tx.Model(&OFGame{}).Where("user_id=?", user).Updates(map[string]any{"bin_data": GzipBin(after), "updated_at": time.Now()})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return errors.New("player save unavailable")
	}
	return nil
}
