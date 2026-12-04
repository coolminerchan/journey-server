package db

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type OFEventAnchor struct {
	Scope string `gorm:"primaryKey"`
	Start int64
}

func EventStart(scope string, preferred int64, now time.Time) (int64, error) {
	if db == nil {
		return 0, errors.New("event database unavailable")
	}
	if preferred <= 0 {
		preferred = now.Unix()
	}
	anchor := OFEventAnchor{scope, preferred}
	if e := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&anchor).Error; e != nil {
		return 0, e
	}
	var saved OFEventAnchor
	e := db.Where("scope=?", scope).Take(&saved).Error
	return saved.Start, e
}

type OFKoiNumber struct {
	Scope  string `gorm:"primaryKey"`
	Code   string `gorm:"primaryKey"`
	Player uint32
}

func CommitKoiNumbers(player uint32, scope string, codes []string, before, after []byte) error {
	return PersistAndWait(player, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			for _, code := range codes {
				if e := tx.Create(&OFKoiNumber{scope, code, player}).Error; e != nil {
					return e
				}
			}
			return updateRewardSave(tx, player, before, after)
		})
	})
}
