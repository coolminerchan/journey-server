package db

import (
	"errors"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OFChannelChat struct {
	ID        uint64 `gorm:"primaryKey;autoIncrement"`
	Kind      int32  `gorm:"not null;index:channel_history,priority:1"`
	SceneID   uint32 `gorm:"not null;index:channel_history,priority:2"`
	ChannelID uint32 `gorm:"not null;index:channel_history,priority:3"`
	UserID    uint32 `gorm:"not null"`
	SourceKey string `gorm:"size:64;not null;uniqueIndex:channel_message_source"`
	OFChatMsg
}

func channelChatScope(kind int32, sceneID, channelID uint32) bool {
	return channelID > 0 && (kind == 0 && sceneID > 0 || kind == 1 && sceneID == 0)
}

// A channel message is durable before it is acknowledged or queued for peers.
// Each room retains its last 200 messages; private conversations use their own
// existing table and never enter this history domain.
func RecordChannelChat(row *OFChannelChat) (bool, error) {
	if db == nil || row == nil || !channelChatScope(row.Kind, row.SceneID, row.ChannelID) || row.UserID == 0 || len(row.SourceKey) != 64 || row.SendTime <= 0 || len(row.Text) > 8192 || !utf8.ValidString(row.Text) {
		return false, errors.New("invalid channel message")
	}
	inserted := false
	err := db.Transaction(func(tx *gorm.DB) error {
		r := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			var old OFChannelChat
			if err := tx.Where("source_key = ?", row.SourceKey).First(&old).Error; err != nil {
				return err
			}
			if old.Kind != row.Kind || old.SceneID != row.SceneID || old.ChannelID != row.ChannelID || old.UserID != row.UserID || old.Text != row.Text || old.Expression != row.Expression {
				return errors.New("channel message replay differs")
			}
			return nil
		}
		inserted = true
		var cutoff OFChannelChat
		if err := tx.Select("id").Where("kind = ? AND scene_id = ? AND channel_id = ?", row.Kind, row.SceneID, row.ChannelID).Order("id DESC").Offset(199).Limit(1).Find(&cutoff).Error; err != nil {
			return err
		}
		if cutoff.ID != 0 {
			return tx.Where("kind = ? AND scene_id = ? AND channel_id = ? AND id < ?", row.Kind, row.SceneID, row.ChannelID, cutoff.ID).Delete(&OFChannelChat{}).Error
		}
		return nil
	})
	return inserted && err == nil, err
}

func ChannelChatHistory(kind int32, sceneID, channelID uint32, limit int) ([]OFChannelChat, error) {
	if db == nil || !channelChatScope(kind, sceneID, channelID) || limit < 1 || limit > 200 {
		return nil, errors.New("invalid channel history scope")
	}
	var rows []OFChannelChat
	err := db.Where("kind = ? AND scene_id = ? AND channel_id = ?", kind, sceneID, channelID).Order("id DESC").Limit(limit).Find(&rows).Error
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows, err
}
