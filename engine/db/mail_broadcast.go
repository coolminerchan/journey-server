package db

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gucooing/lolo/pkg/upgradematerials"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Only stackable resources with a proven currency inventory path are offered.
// This does not turn arbitrary equipment/paid subscription IDs into grants.
var mailCurrencyIDs = [...]uint32{101, 102, 104, 108, 109, 110, 114, 119, 126, 134, 6044}

func MailAwardSupported(id uint32) bool {
	_, material := upgradematerials.Lookup(id)
	return material || slices.Contains(mailCurrencyIDs[:], id)
}

type BroadcastContent struct {
	RecipientUID uint32      `json:"recipient_uid,omitempty"`
	Sender       string      `json:"sender"`
	Title        string      `json:"title"`
	Content      string      `json:"content"`
	Days         uint32      `json:"days"`
	Awards       []MailAward `json:"awards"`
}
type OFMailBroadcast struct {
	ID          string `gorm:"primaryKey;size:36" json:"id"`
	Discarded   bool   `gorm:"not null;default:false" json:"-"`
	PayloadSHA  string `gorm:"size:64;not null" json:"-"`
	AudienceSHA string `gorm:"size:64;not null" json:"-"`
	SentAt      int64  `json:"sent_at"`
	Recipients  uint32 `json:"recipients"`
	Sender      string `json:"sender"`
	Title       string `json:"title"`
	Content     string `json:"content"`
	Days        uint32 `json:"days"`
	AwardsJSON  []byte `json:"-"`
}
type BroadcastPreview struct {
	Recipients  uint32 `json:"recipients"`
	AudienceSHA string `json:"audience_sha256"`
	PayloadSHA  string `json:"payload_sha256"`
}

var broadcastID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func digestJSON(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func ValidateBroadcastContent(c BroadcastContent) error {
	for _, s := range []string{c.Sender, c.Title, c.Content} {
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return errors.New("邮件内容无效")
		}
	}
	if strings.TrimSpace(c.Sender) == "" || utf8.RuneCountInString(c.Sender) > 40 || strings.TrimSpace(c.Title) == "" || utf8.RuneCountInString(c.Title) > 100 || strings.TrimSpace(c.Content) == "" || utf8.RuneCountInString(c.Content) > 8000 || c.Days < 1 || c.Days > 90 || len(c.Awards) > len(upgradematerials.All)+len(mailCurrencyIDs) {
		return errors.New("请检查发件人、标题、正文、有效天数（1–90）和奖励")
	}
	seen := map[uint32]bool{}
	for _, a := range c.Awards {
		if !MailAwardSupported(a.ItemID) || a.Num < 1 || a.Num > 1000000 || seen[a.ItemID] {
			return errors.New("奖励须为可选资源，每项1至1000000且不重复")
		}
		seen[a.ItemID] = true
	}
	return nil
}
func broadcastOwners(tx *gorm.DB, uid uint32) ([]OFUser, error) {
	if uid != 0 {
		tx = tx.Where("sdk_uid = ?", uid)
	}
	var owners []OFUser
	err := tx.Model(&OFUser{}).Select("user_id", "sdk_uid").Where("user_id > 0 AND sdk_uid > 0").Order("user_id").Limit(100001).Find(&owners).Error
	if err != nil {
		return nil, err
	}
	if len(owners) == 0 || len(owners) > 100000 {
		return nil, errors.New("收件账号为空或超过单批上限")
	}
	return owners, nil
}
func PreviewBroadcastMail(c BroadcastContent) (BroadcastPreview, error) {
	if db == nil {
		return BroadcastPreview{}, errors.New("邮件数据库不可用")
	}
	if err := ValidateBroadcastContent(c); err != nil {
		return BroadcastPreview{}, err
	}
	owners, err := broadcastOwners(db, c.RecipientUID)
	if err != nil {
		return BroadcastPreview{}, err
	}
	return BroadcastPreview{Recipients: uint32(len(owners)), AudienceSHA: digestJSON(owners), PayloadSHA: digestJSON(c)}, nil
}
func SendBroadcastMail(id string, c BroadcastContent, audienceSHA string, now time.Time) (*OFMailBroadcast, []*OFMail, bool, error) {
	if db == nil || !broadcastID.MatchString(id) || len(audienceSHA) != 64 {
		return nil, nil, false, errors.New("邮件批次无效")
	}
	if err := ValidateBroadcastContent(c); err != nil {
		return nil, nil, false, err
	}
	payloadSHA := digestJSON(c)
	var receipt *OFMailBroadcast
	var issued []*OFMail
	repeated := false
	err := db.Transaction(func(tx *gorm.DB) error {
		var old OFMailBroadcast
		err := tx.Where("id = ?", id).Take(&old).Error
		if err == nil {
			if old.Discarded {
				return errors.New("此预览已删除，请重新预览")
			}
			if old.PayloadSHA != payloadSHA || old.AudienceSHA != audienceSHA {
				return errors.New("邮件批次内容已改变，请重新预览")
			}
			receipt = &old
			repeated = true
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		owners, err := broadcastOwners(tx, c.RecipientUID)
		if err != nil {
			return err
		}
		if digestJSON(owners) != audienceSHA {
			return errors.New("收件账号已变化，请重新预览后发送")
		}
		attachments, err := json.Marshal(c.Awards)
		if err != nil {
			return err
		}
		if c.Awards == nil {
			attachments = []byte("[]")
		}
		receipt = &OFMailBroadcast{ID: id, PayloadSHA: payloadSHA, AudienceSHA: audienceSHA, SentAt: now.Unix(), Recipients: uint32(len(owners)), Sender: c.Sender, Title: c.Title, Content: c.Content, Days: c.Days, AwardsJSON: attachments}
		if err := tx.Create(receipt).Error; err != nil {
			return err
		}
		for _, u := range owners {
			for offset := 0; ; offset += 7 {
				part := attachments
				key := "broadcast:" + id
				if len(c.Awards) > 7 {
					end := min(offset+7, len(c.Awards))
					part, err = json.Marshal(c.Awards[offset:end])
					if err != nil {
						return err
					}
					key = fmt.Sprintf("broadcast:%s:%d", id, offset/7+1)
				}
				row := &OFMail{UserID: u.UserId, SdkUID: u.SdkUid, SourceKey: key, SentAt: now.Unix(), ExpiresAt: now.Add(time.Duration(c.Days) * 24 * time.Hour).Unix(), Sender: c.Sender, Title: c.Title, Content: c.Content, Attachments: part}
				if err := tx.Create(row).Error; err != nil {
					return err
				}
				if row.ID == 0 {
					return fmt.Errorf("邮件ID无效")
				}
				issued = append(issued, row)
				if offset+7 >= len(c.Awards) {
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, false, err
	}
	return receipt, issued, repeated, nil
}

// The unique batch ID is shared with SendBroadcastMail. Whichever transaction
// commits first determines whether a delayed send can deliver anything.
func DiscardBroadcastPreview(id string) (delivered bool, err error) {
	if db == nil || !broadcastID.MatchString(id) {
		return false, errors.New("邮件批次无效")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		marker := OFMailBroadcast{ID: id, Discarded: true}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&marker).Error; err != nil {
			return err
		}
		var batch OFMailBroadcast
		if err := tx.Select("discarded").Where("id = ?", id).Take(&batch).Error; err != nil {
			return err
		}
		delivered = !batch.Discarded
		return nil
	})
	return delivered, err
}

func RecentBroadcastMails() ([]OFMailBroadcast, error) {
	var rows []OFMailBroadcast
	if db == nil {
		return nil, errors.New("邮件数据库不可用")
	}
	err := db.Where("discarded = ?", false).Order("sent_at DESC,id DESC").Limit(20).Find(&rows).Error
	return rows, err
}

type BroadcastOutcomes struct {
	Delivered []string `json:"delivered_ids"`
	Discarded []string `json:"discarded_ids"`
}

func BroadcastBatchOutcomes(ids []string) (BroadcastOutcomes, error) {
	out := BroadcastOutcomes{Delivered: []string{}, Discarded: []string{}}
	if db == nil {
		return out, errors.New("邮件数据库不可用")
	}
	if len(ids) == 0 || len(ids) > 100 {
		return out, errors.New("每次可核对1至100个邮件批次")
	}
	for _, id := range ids {
		if !broadcastID.MatchString(id) {
			return out, errors.New("邮件批次无效")
		}
	}
	var batches []OFMailBroadcast
	if err := db.Select("id", "discarded").Where("id IN ?", ids).Find(&batches).Error; err != nil {
		return out, err
	}
	for _, batch := range batches {
		if batch.Discarded {
			out.Discarded = append(out.Discarded, batch.ID)
		} else {
			out.Delivered = append(out.Delivered, batch.ID)
		}
	}
	return out, nil
}

func BroadcastMailExists(id string) (bool, error) {
	if db == nil || !broadcastID.MatchString(id) {
		return false, errors.New("邮件批次无效")
	}
	var count int64
	err := db.Model(&OFMailBroadcast{}).Where("id = ?", id).Count(&count).Error
	return count == 1, err
}

func DeliveredBroadcastIDs(ids []string) ([]string, error) {
	outcomes, err := BroadcastBatchOutcomes(ids)
	return outcomes.Delivered, err
}
