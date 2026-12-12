package db

import (
	"errors"
	"gorm.io/gorm"
)

// 家园数据
type OFHome struct {
	ID                     uint64 `gorm:"primarykey;autoIncrement"`
	UserID                 uint32 `gorm:"index;uniqueIndex:idx_id"`
	SceneID                uint32 `gorm:"index;uniqueIndex:idx_id"`
	GardenName             string
	LikesNum               int64
	AccessPlayerNum        int64
	LeftLikeNum            uint32
	IsOpen                 bool
	Password               string
	PasswordExpireTime     int64
	GardenFurnitureInfoMap []byte
	PlacedCharacterMap     []byte
}

// 获取/创建家园
func GetOFHome(userId, sceneId uint32) (*OFHome, error) {
	h := &OFHome{
		UserID:  userId,
		SceneID: sceneId,
	}
	err := db.Where("user_id = ? AND scene_id = ?", userId, sceneId).
		FirstOrCreate(&h).Error
	return h, err
}

// 更新家园
func SaveOFHome(h *OFHome) error {
	return db.Save(h).Error
}

// The player's installed-item counters and the house placements must commit together.
func CommitHomePlacement(user, scene uint32, id uint64, player, layout, residents []byte, removed []int64) error {
	if db == nil || user == 0 || id == 0 || scene == 0 || len(player) == 0 {
		return errors.New("invalid home placement")
	}
	return PersistAndWait(user, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			r := tx.Model(&OFHome{}).Where("id=? AND user_id=? AND scene_id=?", id, user, scene).Updates(map[string]any{"garden_furniture_info_map": layout, "placed_character_map": residents})
			if r.Error != nil {
				return r.Error
			}
			if r.RowsAffected != 1 {
				var n int64
				if e := tx.Model(&OFHome{}).Where("id=? AND user_id=? AND scene_id=?", id, user, scene).Count(&n).Error; e != nil {
					return e
				}
				if n != 1 {
					return errors.New("house changed")
				}
			}
			// Also remove any dormant chess checkpoint before the furniture ID can be reused.
			for len(removed) > 0 {
				n := min(len(removed), 256)
				if e := tx.Where("channel_id = ? AND furniture_id IN ?", user, removed[:n]).Delete(&OFGomokuTable{}).Error; e != nil {
					return e
				}
				removed = removed[n:]
			}
			return savePlayerBlob(tx, &OFGame{UserId: user, BinData: player})
		})
	})
}
