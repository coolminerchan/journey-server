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
	// Rows from before this feature have no local owner or registration
	// timestamp and must not be included in a new draw.
	SdkUID              uint32
	OpenedAt, EnteredAt int64
}

func CommitKoiNumbers(player uint32, period KoiPeriod, now time.Time, codes []string, before, after []byte) error {
	return PersistAndWait(player, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if now.Unix() < period.Open || now.Unix() > period.Deadline {
				return errors.New("koi registration closed")
			}
			if err := lockKoiPeriod(tx, period); err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&OFLocalKoiDraw{}).Where("scope=?", period.Scope).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return errors.New("koi draw already completed")
			}
			var owner OFUser
			if err := tx.Select("sdk_uid").Where("user_id=?", player).Limit(1).Find(&owner).Error; err != nil {
				return err
			}
			for _, code := range codes {
				if e := tx.Create(&OFKoiNumber{Scope: period.Scope, Code: code, Player: player, SdkUID: owner.SdkUid, OpenedAt: period.Open, EnteredAt: now.Unix()}).Error; e != nil {
					return e
				}
			}
			return updateRewardSave(tx, player, before, after)
		})
	})
}
