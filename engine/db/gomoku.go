package db

import (
	"errors"
	"gorm.io/gorm"
)

type OFGomokuTable struct {
	ChannelID   uint32 `gorm:"primaryKey;autoIncrement:false"`
	FurnitureID int64  `gorm:"primaryKey;autoIncrement:false"`
	State       []byte
}

func GomokuTable(channel uint32, furniture int64) ([]byte, error) {
	var table OFGomokuTable
	if db == nil || channel == 0 || furniture <= 0 {
		return nil, errors.New("invalid chess table")
	}
	err := db.Where("channel_id = ? AND furniture_id = ?", channel, furniture).Take(&table).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return table.State, err
}
func SaveGomokuTable(channel uint32, furniture int64, raw []byte) error {
	if db == nil || channel == 0 || furniture <= 0 {
		return errors.New("invalid chess table")
	}
	if len(raw) == 0 {
		return db.Where("channel_id = ? AND furniture_id = ?", channel, furniture).Delete(&OFGomokuTable{}).Error
	}
	return db.Save(&OFGomokuTable{ChannelID: channel, FurnitureID: furniture, State: raw}).Error
}
