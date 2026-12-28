package db

import (
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gucooing/lolo/pkg/upgradematerials"
	"math"
	"slices"
	"strings"
	"time"
)

// Deleted/expired mail stays as a receipt. Removing its daily unique key would
// permit the same UID to receive another copy after deleting a claimed letter.
type OFMail struct {
	ID          uint32 `gorm:"primaryKey;autoIncrement"`
	UserID      uint32 `gorm:"not null;index:mail_owner"`
	SdkUID      uint32 `gorm:"not null;uniqueIndex:mail_recipient_source,priority:1"`
	SourceKey   string `gorm:"size:96;not null;uniqueIndex:mail_recipient_source,priority:2"`
	SentAt      int64
	ExpiresAt   int64
	Sender      string `gorm:"size:128"`
	Title       string `gorm:"size:256"`
	Content     string
	Attachments []byte
	Readed      bool
	Claimed     bool
	Collected   bool
	Deleted     bool
}

type MailAward struct {
	ItemID uint32 `json:"item_id"`
	Num    int64  `json:"num"`
}

var ErrMailChanged = errors.New("mail claim or inventory changed; reload before retry")
var ErrMailCollectLimit = errors.New("mail collection limit")

func (m *OFMail) Awards() ([]MailAward, error) {
	var result []MailAward
	if len(m.Attachments) > 16384 || json.Unmarshal(m.Attachments, &result) != nil || len(result) > 16 {
		return nil, errors.New("invalid mail attachments")
	}
	if m.IsLocalKoi() {
		if !validLocalKoiAwards(result) {
			return nil, errors.New("invalid local koi mail")
		}
		return result, nil
	}
	for _, row := range result {
		wishStone := row.ItemID == 125 && strings.HasPrefix(m.SourceKey, "wish-rollover:")
		legacy := strings.HasPrefix(m.SourceKey, "broadcast:") && upgradematerials.LegacyStarToken(row.ItemID)
		if (!MailAwardSupported(row.ItemID) && !wishStone && !legacy && !m.IsWelcomeBadgeAward(row)) || row.Num < 1 || row.Num > 1000000 {
			return nil, errors.New("unsupported mail attachment")
		}
	}
	return result, nil
}

func IssueDailyTestMails(now time.Time, userID uint32, amount int64, sender, title, content string) ([]*OFMail, error) {
	return issueDailyTestMails(db, now, userID, amount, sender, title, content)
}

func issueDailyTestMails(database *gorm.DB, now time.Time, userID uint32, amount int64, sender, title, content string) ([]*OFMail, error) {
	if database == nil || amount < 1 || amount > 1000000 || sender != "Journey测试服" {
		return nil, errors.New("daily mail database or policy unavailable")
	}
	local := now.In(time.FixedZone("Asia/Shanghai", 8*3600))
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	key := "local-daily-diamond:" + day.Format("2006-01-02")
	attachments, _ := json.Marshal([]MailAward{{ItemID: 108, Num: amount}})
	var issued []*OFMail
	err := database.Transaction(func(tx *gorm.DB) error {
		query := tx.Model(&OFUser{}).Select("user_id", "sdk_uid").Where("user_id > 0 AND sdk_uid > 0")
		if userID != 0 {
			query = query.Where("user_id = ?", userID)
		}
		var owners []OFUser
		if err := query.Order("user_id").Find(&owners).Error; err != nil {
			return err
		}
		for _, owner := range owners {
			mail := &OFMail{UserID: owner.UserId, SdkUID: owner.SdkUid, SourceKey: key, SentAt: now.Unix(), ExpiresAt: local.AddDate(0, 0, 30).Unix(), Sender: sender, Title: title, Content: content, Attachments: attachments}
			result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "sdk_uid"}, {Name: "source_key"}}, DoNothing: true}).Create(mail)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 1 {
				if mail.ID == 0 {
					return errors.New("invalid mail id")
				}
				issued = append(issued, mail)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return issued, nil
}

func GetPlayerMails(userID uint32, now time.Time) ([]*OFMail, error) {
	if db == nil || userID == 0 {
		return nil, errors.New("mail database unavailable")
	}
	var rows []*OFMail
	// The native list has no page parameter. Keep actionable letters first so
	// claiming or deleting the current window exposes the next older letters.
	err := db.Where("user_id = ? AND deleted = ? AND expires_at > ?", userID, false, now.Unix()).Order("claimed ASC, readed ASC, id DESC").Limit(1000).Find(&rows).Error
	return rows, err
}

type mailInventoryRow struct {
	ID  uint32 `json:"itemId"`
	Num int64  `json:"num"`
}
type mailInventory map[uint32]mailInventoryRow

func readMailInventory(raw []byte) (mailInventory, error) {
	var saved struct {
		Item struct {
			Base mailInventory `json:"itemBaseInfo"`
		} `json:"item"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &saved) != nil {
		return nil, errors.New("invalid player inventory snapshot")
	}
	return saved.Item.Base, nil
}
func (m mailInventory) balance(id uint32) (int64, error) {
	v := m[id]
	if v.Num < 0 || v.ID != 0 && v.ID != id {
		return 0, errors.New("invalid mail resource inventory")
	}
	return v.Num, nil
}
func mailResourceBalance(raw []byte, id uint32) (int64, error) {
	m, e := readMailInventory(raw)
	if e != nil {
		return 0, e
	}
	return m.balance(id)
}
func MailBalance(raw []byte) (int64, error) { return mailResourceBalance(raw, 108) }

// The recipient, claim receipt and new inventory snapshot commit together.
// The durable count includes deleted/expired claimed letters. A stale process
// cannot claim a different letter using a pre-claim inventory, while legitimate
// unflushed rewards in the current process are retained in the same snapshot.
func CommitMailRewardSnapshot(userID uint32, ids []uint32, before, after []byte, now time.Time) error {
	if db == nil || userID == 0 || len(ids) == 0 || len(ids) > 1000 {
		return errors.New("invalid mail snapshot")
	}
	unique := map[uint32]bool{}
	for _, id := range ids {
		if id == 0 || unique[id] {
			return errors.New("invalid duplicate mail id")
		}
		unique[id] = true
	}
	var oldRevision, newRevision struct {
		Value uint64 `json:"mailClaimRevision"`
	}
	if json.Unmarshal(before, &oldRevision) != nil || json.Unmarshal(after, &newRevision) != nil || oldRevision.Value > math.MaxUint64-uint64(len(ids)) || newRevision.Value != oldRevision.Value+uint64(len(ids)) {
		return errors.New("invalid mail claim revision")
	}
	return PersistAndWait(userID, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			var stored OFGame
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).Take(&stored).Error; err != nil {
				return err
			}
			var claimedCount int64
			if err := tx.Model(&OFMail{}).Where("user_id = ? AND claimed = ?", userID, true).Count(&claimedCount).Error; err != nil {
				return err
			}
			if claimedCount < 0 || uint64(claimedCount) != oldRevision.Value {
				return ErrMailChanged
			}
			var rows []*OFMail
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id IN ? AND deleted = ? AND claimed = ? AND expires_at > ?", userID, ids, false, false, now.Unix()).Find(&rows).Error; err != nil {
				return err
			}
			if len(rows) != len(ids) {
				return ErrMailChanged
			}
			totals := map[uint32]int64{}
			var koiLetters int64
			uniqueBadges := map[uint32]bool{}
			for _, mail := range rows {
				awards, err := mail.Awards()
				if err != nil {
					return err
				}
				if mail.IsLocalKoi() {
					var count int64
					if e := tx.Model(&OFUser{}).Where("user_id=? AND sdk_uid=? AND sdk_uid>0", userID, mail.SdkUID).Count(&count).Error; e != nil {
						return e
					}
					if count != 1 {
						return ErrMailChanged
					}
					koiLetters++
					continue
				}
				for _, award := range awards {
					if mail.IsWelcomeBadgeAward(award) {
						uniqueBadges[award.ItemID] = true
						continue
					}
					if totals[award.ItemID] > math.MaxInt64-award.Num {
						return errors.New("mail amount overflow")
					}
					totals[award.ItemID] += award.Num
				}
			}
			for _, id := range append(slices.Clone(mailCurrencyIDs[:]), 125) {
				if _, ok := totals[id]; !ok {
					totals[id] = 0
				}
			}
			original, err := readMailInventory(before)
			if err != nil {
				return err
			}
			updated, err := readMailInventory(after)
			if err != nil {
				return err
			}
			for id := range uniqueBadges {
				balance, err := original.balance(id)
				if err != nil {
					return err
				}
				if balance == 0 {
					totals[id] = 1
				} else {
					totals[id] = 0
				}
			}
			if koiLetters > 0 {
				for _, id := range []uint32{KoiFrame, KoiBadge} {
					have, e := original.balance(id)
					if e != nil {
						return e
					}
					copies := koiLetters
					if have == 0 && totals[id] == 0 {
						totals[id] = 1
						copies--
					} else {
						totals[id] += 0
					}
					totals[102] += copies * KoiDuplicateStars
				}
			}
			for id := range totals {
				expected, err := original.balance(id)
				if err != nil {
					return err
				}
				next, err := updated.balance(id)
				if err != nil {
					return err
				}
				total := totals[id]
				if expected > math.MaxInt64-total || next != expected+total {
					return fmt.Errorf("mail reward snapshot amount mismatch for %d", id)
				}
			}
			result := tx.Model(&OFMail{}).Where("user_id = ? AND id IN ? AND deleted = ? AND claimed = ? AND expires_at > ?", userID, ids, false, false, now.Unix()).Updates(map[string]any{"claimed": true, "readed": true})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(ids)) {
				return ErrMailChanged
			}
			return savePlayerBlob(tx, &OFGame{UserId: userID, BinData: GzipBin(after)})
		})
	})
}

func ReadPlayerMail(userID, id uint32, now time.Time) error {
	if db == nil || userID == 0 || id == 0 {
		return ErrMailChanged
	}
	result := db.Model(&OFMail{}).Where("user_id = ? AND id = ? AND deleted = ? AND expires_at > ?", userID, id, false, now.Unix()).Update("readed", true)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		var count int64
		if err := db.Model(&OFMail{}).Where("user_id = ? AND id = ? AND deleted = ? AND expires_at > ?", userID, id, false, now.Unix()).Count(&count).Error; err != nil || count != 1 {
			return ErrMailChanged
		}
	}
	return nil
}

func DeleteReadPlayerMails(userID uint32, now time.Time) ([]uint32, error) {
	if db == nil || userID == 0 {
		return nil, ErrMailChanged
	}
	var ids []uint32
	err := db.Transaction(func(tx *gorm.DB) error {
		var cursor uint32
		for len(ids) < 1000 {
			var rows []*OFMail
			if err := tx.Where("user_id = ? AND deleted = ? AND readed = ? AND collected = ? AND expires_at > ? AND id > ?", userID, false, true, false, now.Unix(), cursor).Order("id ASC").Limit(200).Find(&rows).Error; err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			page := make([]uint32, 0, len(rows))
			for _, r := range rows {
				cursor = r.ID
				awards, err := r.Awards()
				if err != nil {
					return err
				}
				if r.Claimed || len(awards) == 0 {
					page = append(page, r.ID)
					if len(ids)+len(page) == 1000 {
						break
					}
				}
			}
			if len(page) > 0 {
				res := tx.Model(&OFMail{}).Where("user_id = ? AND id IN ? AND deleted = ? AND readed = ? AND collected = ?", userID, page, false, true, false).Update("deleted", true)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != int64(len(page)) {
					return ErrMailChanged
				}
				ids = append(ids, page...)
			}
			if len(rows) < 200 {
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func CollectPlayerMail(userID, id uint32, now time.Time, limit uint32) (bool, error) {
	if db == nil || userID == 0 || id == 0 || limit == 0 || limit > 1000 {
		return false, errors.New("invalid mail collection configuration")
	}
	var collected bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var owner OFUser
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).Take(&owner).Error; err != nil {
			return err
		}
		var row OFMail
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND id = ? AND deleted = ? AND expires_at > ?", userID, id, false, now.Unix()).Take(&row).Error; err != nil {
			return err
		}
		collected = !row.Collected
		if collected {
			var count int64
			if err := tx.Model(&OFMail{}).Where("user_id = ? AND collected = ? AND deleted = ? AND expires_at > ?", userID, true, false, now.Unix()).Count(&count).Error; err != nil {
				return err
			}
			if count >= int64(limit) {
				return ErrMailCollectLimit
			}
		}
		return tx.Model(&OFMail{}).Where("user_id = ? AND id = ?", userID, id).Update("collected", collected).Error
	})
	if err != nil {
		return false, err
	}
	return collected, nil
}

// Persist the dated completion receipts and their single corresponding letter together.
func CommitWishRollover(user uint32, day string, awards []MailAward, after []byte, now time.Time) (*OFMail, error) {
	if user == 0 || len(awards) == 0 || len(after) == 0 {
		return nil, errors.New("invalid wish rollover")
	}
	if _, e := time.Parse("2006-01-02", day); e != nil {
		return nil, e
	}
	raw, e := json.Marshal(awards)
	if e != nil {
		return nil, e
	}
	mail := &OFMail{UserID: user, SourceKey: "wish-rollover:" + day, SentAt: now.Unix(), ExpiresAt: now.AddDate(0, 0, 30).Unix(), Sender: "祈愿树", Title: "每日祈愿任务奖励", Content: fmt.Sprintf("这是 %s 已完成、尚未领取的祈愿任务奖励。", day), Attachments: raw}
	if _, e = mail.Awards(); e != nil {
		return nil, e
	}
	issued := false
	e = PersistAndWait(user, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			var owner OFUser
			if e := tx.Select("user_id", "sdk_uid").Where("user_id = ? AND sdk_uid > 0", user).Take(&owner).Error; e != nil {
				return e
			}
			mail.SdkUID = owner.SdkUid
			r := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "sdk_uid"}, {Name: "source_key"}}, DoNothing: true}).Create(mail)
			if r.Error != nil {
				return r.Error
			}
			issued = r.RowsAffected == 1
			return savePlayerBlob(tx, &OFGame{UserId: user, BinData: GzipBin(after)})
		})
	})
	if e != nil || !issued {
		return nil, e
	}
	return mail, nil
}
