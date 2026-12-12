package db

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/saveformat"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OFGame struct {
	UserId    uint32    `gorm:"primaryKey;not null;index:user_id"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`
	BinData   GzipBin
	Basic     *OFGameBasic `gorm:"foreignKey:UserId"`
}

type GzipBin []byte

func (g *GzipBin) Scan(value interface{}) error {
	bytes, ok := value.([]byte)
	if !ok {
		return fmt.Errorf("unsupported binary save type %T", value)
	}
	data, err := alg.UnGzip(bytes)
	if err != nil {
		return err
	}
	if len(data) > 0 {
		var header saveformat.Header
		if err = json.Unmarshal(data, &header); err != nil {
			return err
		}
		if err = header.Validate(); err != nil {
			return err
		}
	}
	*g = data
	return nil
}

func (g GzipBin) Value() (driver.Value, error) {
	if len(g) == 0 {
		return nil, nil
	}
	return alg.CompGzip(g)
}

// GetOFGameByUserId 使用UserId拉取数据 如果不存在就添加
func GetOFGameByUserId(userId uint32) (*OFGame, error) {
	if userId == 0 {
		return nil, errors.New("missing user ID")
	}
	user := &OFGame{
		UserId: userId,
	}
	err := db.FirstOrCreate(&user).Error
	return user, err
}

// ReadOFGameBin never creates a player when checking an offline relationship.
func ReadOFGameBin(userId uint32) ([]byte, error) {
	if userId == 0 {
		return nil, errors.New("missing user ID")
	}
	var game OFGame
	err := db.Select("user_id", "bin_data").Where("user_id = ?", userId).Take(&game).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return game.BinData, err
}

// SaveOFGameBin 更新玩家 blob 数据。bin 由调用方在主循环上序列化好传入,
// gzip 由 GzipBin.Value 在本(落库)协程完成。
func SaveOFGameBin(userId uint32, bin []byte) error {
	if userId == 0 {
		return errors.New("missing user ID")
	}
	info := &OFGame{
		UserId:  userId,
		BinData: bin,
	}
	return savePlayerBlob(db, info)
}

// Only the blob and its modification time are owned by a gameplay save.
func savePlayerBlob(tx *gorm.DB, info *OFGame) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"bin_data", "updated_at"}),
	}).Create(info).Error
}

// 判断玩家是否存在
func IsUserExists(userId uint32) bool {
	var count int64
	db.Model(&OFGame{}).Where("user_id = ?", userId).Count(&count)
	return count > 0
}
