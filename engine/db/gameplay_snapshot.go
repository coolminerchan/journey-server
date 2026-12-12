package db

import (
	"errors"
	"gorm.io/gorm"
)

// The earned level and its inventory/reward receipt must survive or roll back
// together. Queue ordering is supplied by the existing per-player persister.
func SaveGameplaySnapshot(userID uint32, raw []byte, level, exp uint32) error {
	return saveGameplayRewardSnapshot(userID, raw, level, exp, nil)
}

func saveGameplayRewardSnapshot(userID uint32, raw []byte, level, exp uint32, records []*OFGachaRecord) error {
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := savePlayerBlob(tx, &OFGame{UserId: userID, BinData: raw}); e != nil {
			return e
		}
		changed := tx.Model(&OFGameBasic{}).Where("user_id = ?", userID).Updates(map[string]any{"level": level, "exp": exp})
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected == 0 {
			var count int64
			if e := tx.Model(&OFGameBasic{}).Where("user_id = ?", userID).Count(&count).Error; e != nil {
				return e
			}
			if count != 1 {
				return errors.New("missing player basic for gameplay snapshot")
			}
		}
		if len(records) > 0 {
			return tx.Create(&records).Error
		}
		return nil
	})
	if err == nil {
		basicCache.Del(userID)
	}
	return err
}

func CommitGameplayRewardSnapshot(userID uint32, raw []byte, level, exp uint32, records []*OFGachaRecord) error {
	if db == nil || userID == 0 || len(raw) == 0 {
		return errors.New("gameplay snapshot database unavailable")
	}
	return PersistAndWait(userID, func() error { return saveGameplayRewardSnapshot(userID, raw, level, exp, records) })
}

// Quest rewards may include player experience. Their earned level, inventory
// and receipt commit in the same synchronous per-player snapshot.
func CommitGameplaySnapshot(userID uint32, raw []byte, level, exp uint32) error {
	if db == nil || userID == 0 || len(raw) == 0 {
		return errors.New("gameplay snapshot database unavailable")
	}
	return PersistAndWait(userID, func() error { return SaveGameplaySnapshot(userID, raw, level, exp) })
}
