package db

import (
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Local likes stay separate from imported home data. A later furniture save
// cannot overwrite this counter with the cached pre-like snapshot.
type OFGardenLike struct {
	UserID   uint32 `gorm:"primaryKey;autoIncrement:false"`
	Day      string `gorm:"primaryKey;size:10"`
	TargetID uint32 `gorm:"primaryKey;autoIncrement:false;index"`
	Count    uint32
}

var ErrGardenLikeLimit = errors.New("daily garden like limit")

func GardenLikesUsed(user uint32, day string) (uint32, error) {
	if db == nil {
		return 0, nil
	}
	var n uint32
	err := db.Model(&OFGardenLike{}).Select("COALESCE(SUM(count),0)").Where("user_id=? AND day=?", user, day).Scan(&n).Error
	return n, err
}
func GardenLikeAdded(target uint32) (int64, error) {
	if db == nil {
		return 0, nil
	}
	var n int64
	err := db.Model(&OFGardenLike{}).Select("COALESCE(SUM(count),0)").Where("target_id=?", target).Scan(&n).Error
	return n, err
}
func AddGardenLike(user, target uint32, day string, limit uint32) (uint32, int64, error) {
	var used uint32
	var total int64
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Model(&OFGardenLike{}).Select("COALESCE(SUM(count),0)").Where("user_id=? AND day=?", user, day).Scan(&used).Error; e != nil {
			return e
		}
		if used >= limit {
			return ErrGardenLikeLimit
		}
		row := &OFGardenLike{UserID: user, Day: day, TargetID: target, Count: 1}
		if e := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "day"}, {Name: "target_id"}}, DoUpdates: clause.Assignments(map[string]any{"count": gorm.Expr("count+1")})}).Create(row).Error; e != nil {
			return e
		}
		used++
		return tx.Model(&OFGardenLike{}).Select("COALESCE(SUM(count),0)").Where("target_id=?", target).Scan(&total).Error
	})
	return used, total, err
}

type GardenLikeRecord struct {
	UserID uint32
	Count  uint32
}

func GardenLikeRecords(target uint32) ([]GardenLikeRecord, error) {
	out := []GardenLikeRecord{}
	err := db.Model(&OFGardenLike{}).Select("user_id,SUM(count) AS count").Where("target_id=?", target).Group("user_id").Order("count DESC,user_id").Limit(1000).Scan(&out).Error
	return out, err
}
