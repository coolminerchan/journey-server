package db

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Persist the draw even for an empty edition. Reopening a catalog slot or
// deleting/claiming mail must never give the same edition another draw.
type OFLocalKoiDraw struct {
	Scope             string `gorm:"primaryKey"`
	Deadline, DrawnAt int64
	Entries, Winners  int
}

type KoiPeriod struct {
	Scope                 string
	Open, Deadline, Close int64
}

const (
	localKoiSource           = "local-koi:260326180/"
	KoiFrame          uint32 = 7243
	KoiBadge          uint32 = 5171
	KoiDuplicateStars int64  = 120
)

func (m *OFMail) IsLocalKoi() bool {
	return strings.HasPrefix(m.SourceKey, localKoiSource) && len(m.SourceKey) <= 96
}

// Only these two inventory items are accepted, once each, for this mail
// source. Generic mail and administrator attachment policies do not change.
func validLocalKoiAwards(a []MailAward) bool {
	return len(a) == 2 && a[0] == (MailAward{ItemID: KoiFrame, Num: 1}) && a[1] == (MailAward{ItemID: KoiBadge, Num: 1})
}

func lockKoiPeriod(tx *gorm.DB, p KoiPeriod) error {
	if !strings.HasPrefix(p.Scope, "260326180/") || p.Open <= 0 || p.Deadline <= p.Open || p.Close < p.Deadline {
		return errors.New("invalid local koi edition")
	}
	var anchor OFEventAnchor
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("scope=? AND start=?", p.Scope, p.Open).Take(&anchor).Error
}

// A registration must still belong to the same local account and save.
// Only read candidates actually sampled, avoiding a full scan of player blobs.
func validKoiEntry(tx *gorm.DB, p KoiPeriod, t OFKoiNumber) (bool, error) {
	var count int64
	if err := tx.Model(&OFUser{}).Where("user_id=? AND sdk_uid=?", t.Player, t.SdkUID).Count(&count).Error; err != nil {
		return false, err
	}
	if count != 1 {
		return false, nil
	}
	var game OFGame
	r := tx.Where("user_id=?", t.Player).Limit(1).Find(&game)
	if r.Error != nil || r.RowsAffected == 0 {
		return false, r.Error
	}
	var saved struct {
		Koi map[string]struct {
			Activity, Issued      uint32
			Open, Deadline, Close int64
			Codes                 []string
		}
	}
	if err := json.Unmarshal(game.BinData, &saved); err != nil {
		return false, err
	}
	a := saved.Koi[p.Scope]
	if a.Activity != 260326180 || a.Open != p.Open || a.Deadline != p.Deadline || a.Close != p.Close || a.Issued > 30 || len(a.Codes) > int(a.Issued) {
		return false, nil
	}
	for _, code := range a.Codes {
		if code == t.Code {
			return true, nil
		}
	}
	return false, nil
}

// One chance per locally registered code, without replacement by account.
// A draw receipt and every winner's letter commit in the same transaction.
func DrawLocalKoi(p KoiPeriod, now time.Time) ([]*OFMail, error) {
	if now.Unix() <= p.Deadline {
		return nil, nil
	}
	var issued []*OFMail
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockKoiPeriod(tx, p); err != nil {
			return err
		}
		draw := OFLocalKoiDraw{Scope: p.Scope, Deadline: p.Deadline, DrawnAt: now.Unix()}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&draw)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		var pool []OFKoiNumber
		if e := tx.Where("scope=? AND opened_at=? AND entered_at BETWEEN ? AND ? AND sdk_uid>0 AND player>0", p.Scope, p.Open, p.Open, p.Deadline).Find(&pool).Error; e != nil {
			return e
		}
		draw.Entries = len(pool)
		attachments, err := json.Marshal([]MailAward{{ItemID: KoiFrame, Num: 1}, {ItemID: KoiBadge, Num: 1}})
		if err != nil {
			return err
		}
		for len(pool) > 0 && len(issued) < 5 {
			index, e := rand.Int(rand.Reader, big.NewInt(int64(len(pool))))
			if e != nil {
				return e
			}
			idx := int(index.Int64())
			win := pool[idx]
			pool[idx] = pool[len(pool)-1]
			pool = pool[:len(pool)-1]
			ok, e := validKoiEntry(tx, p, win)
			if e != nil {
				return e
			}
			if !ok {
				continue
			}
			mail := &OFMail{
				UserID: win.Player, SdkUID: win.SdkUID, SourceKey: "local-koi:" + p.Scope,
				SentAt: now.Unix(), ExpiresAt: now.AddDate(0, 0, 30).Unix(), Sender: "锦鲤活动", Title: "锦鲤大奖",
				Content:     fmt.Sprintf("恭喜！你的兑奖码 %s 在本期锦鲤活动中获奖。领取时已拥有的头像框和徽章，每件折合 120 星石。", win.Code),
				Attachments: attachments,
			}
			if e := tx.Create(mail).Error; e != nil {
				return e
			}
			issued = append(issued, mail)
			remaining := pool[:0]
			for _, ticket := range pool {
				if ticket.SdkUID != win.SdkUID && ticket.Player != win.Player {
					remaining = append(remaining, ticket)
				}
			}
			pool = remaining
		}
		return tx.Model(&draw).Updates(map[string]any{"entries": draw.Entries, "winners": len(issued)}).Error
	})
	if err != nil {
		return nil, err
	}
	return issued, nil
}
