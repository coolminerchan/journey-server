package db

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gucooing/lolo/pkg/activitydata"
	"gucooing/lolo/protocol/proto"
	"strings"
	"time"
)

type OFRedemptionCode struct {
	Hash               string `gorm:"primaryKey;size:64"`
	StartTime, EndTime int64
	Quota, Used        uint32
	Enabled            bool
	Rewards            []byte
}
type OFRedemptionReceipt struct {
	Hash      string `gorm:"primaryKey;size:64"`
	Player    uint32 `gorm:"primaryKey;autoIncrement:false"`
	ClaimedAt int64
}

func redemptionHash(raw string) (string, bool) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if len(code) < 4 || len(code) > 64 {
		return "", false
	}
	for _, ch := range code {
		if !(ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
			return "", false
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(code))), true
}
func CreateRedemptionCode(code string, start, end int64, quota uint32, rewards []activitydata.ActivityReward) error {
	hash, ok := redemptionHash(code)
	if !ok || start < 0 || end <= start || quota == 0 || quota > 1000000 || len(rewards) == 0 || len(rewards) > 12 {
		return errors.New("invalid redemption definition")
	}
	seen := map[uint32]bool{}
	for _, r := range rewards {
		if r.ItemID == 0 || r.ItemNum <= 0 || r.ItemNum > 1000000 || seen[r.ItemID] {
			return errors.New("invalid redemption reward")
		}
		seen[r.ItemID] = true
	}
	b, err := json.Marshal(rewards)
	if err != nil {
		return err
	}
	return db.Create(&OFRedemptionCode{Hash: hash, StartTime: start, EndTime: end, Quota: quota, Enabled: true, Rewards: b}).Error
}
func RedemptionPreview(user uint32, code string, now time.Time) (string, []activitydata.ActivityReward, proto.StatusCode) {
	hash, ok := redemptionHash(code)
	if !ok || user == 0 {
		return "", nil, 890
	}
	var c OFRedemptionCode
	e := db.Where("hash = ? AND enabled=? AND start_time<=? AND end_time>?", hash, true, now.Unix(), now.Unix()).Take(&c).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return "", nil, 890
	}
	if e != nil {
		return "", nil, 893
	}
	var count int64
	if db.Model(&OFRedemptionReceipt{}).Where("hash=? AND player=?", hash, user).Count(&count).Error != nil {
		return "", nil, 893
	}
	if count != 0 {
		return "", nil, 891
	}
	if c.Used >= c.Quota {
		return "", nil, 892
	}
	var rewards []activitydata.ActivityReward
	if json.Unmarshal(c.Rewards, &rewards) != nil || len(rewards) == 0 {
		return "", nil, 893
	}
	return hash, rewards, 1
}
func CommitRedemption(user uint32, hash string, now time.Time, before, after []byte) error {
	return PersistAndWait(user, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			u := tx.Model(&OFRedemptionCode{}).Where("hash=? AND used<quota AND enabled=? AND start_time<=? AND end_time>?", hash, true, now.Unix(), now.Unix()).UpdateColumn("used", gorm.Expr("used+1"))
			if u.Error != nil {
				return u.Error
			}
			if u.RowsAffected != 1 {
				return errors.New("code no longer available")
			}
			if e := tx.Create(&OFRedemptionReceipt{hash, user, now.Unix()}).Error; e != nil {
				return e
			}
			return updateRewardSave(tx, user, before, after)
		})
	})
}
