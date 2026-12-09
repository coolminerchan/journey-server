package db

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const welcomeBadgeSource = "welcome-name-badges-v1:"

//go:embed welcome_badge_ids.json
var welcomeBadgeCatalog []byte

// The catalog is limited to name badges with both Sprite assets in the
// verified TapTap and Bilibili distributions.
var welcomeBadgeIDs = func() []uint32 {
	var ids []uint32
	if json.Unmarshal(welcomeBadgeCatalog, &ids) != nil {
		panic("invalid welcome name badge catalog")
	}
	return ids
}()

func (m *OFMail) IsWelcomeBadgeAward(a MailAward) bool {
	_, ok := slices.BinarySearch(welcomeBadgeIDs, a.ItemID)
	return ok && a.Num == 1 && strings.HasPrefix(m.SourceKey, welcomeBadgeSource)
}

func IssueWelcomeBadgeMails(userID uint32, now time.Time) ([]*OFMail, error) {
	return issueWelcomeBadgeMails(db, userID, now)
}

func issueWelcomeBadgeMails(database *gorm.DB, userID uint32, now time.Time) ([]*OFMail, error) {
	if database == nil || userID == 0 {
		return nil, errors.New("welcome badge mail recipient unavailable")
	}
	// Chunk at the existing attachment limit. The unique source keys are kept
	// after claims and deletions so a later login cannot send the gift again.
	var issued []*OFMail
	err := database.Transaction(func(tx *gorm.DB) error {
		var owner OFUser
		if err := tx.Select("sdk_uid").Where("user_id = ?", userID).Take(&owner).Error; err != nil {
			return err
		}
		if owner.SdkUid == 0 {
			return errors.New("welcome badge mail SDK UID unavailable")
		}
		var count int64
		if err := tx.Model(&OFMail{}).Where("sdk_uid = ? AND source_key = ?", owner.SdkUid, welcomeBadgeSource+"01").Count(&count).Error; err != nil || count > 0 {
			return err
		}
		for offset := 0; offset < len(welcomeBadgeIDs); offset += 16 {
			group := offset/16 + 1
			var awards []MailAward
			for _, id := range welcomeBadgeIDs[offset:min(offset+16, len(welcomeBadgeIDs))] {
				awards = append(awards, MailAward{ItemID: id, Num: 1})
			}
			attachments, err := json.Marshal(awards)
			if err != nil {
				return err
			}
			letter := &OFMail{
				UserID: userID, SdkUID: owner.SdkUid, SourceKey: fmt.Sprintf("%s%02d", welcomeBadgeSource, group),
				SentAt: now.Unix(), ExpiresAt: now.AddDate(1, 0, 0).Unix(),
				Sender: "喵喵", Title: fmt.Sprintf("入服礼包 · 名字徽章 %d/%d", group, (len(welcomeBadgeIDs)+15)/16),
				Content:     "领取后可在角色外观中选择名字前的徽章。已拥有的徽章会保留原数量。",
				Attachments: attachments,
			}
			result := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "sdk_uid"}, {Name: "source_key"}}, DoNothing: true}).Create(letter)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 1 {
				issued = append(issued, letter)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return issued, nil
}
