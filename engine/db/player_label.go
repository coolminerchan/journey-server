package db

import "encoding/json"

// RestoredPlayerLabel is read-only: querying an offline profile must not create
// a blank game record. Existing accounts without captured identity keep their label.
func RestoredPlayerLabel(userID uint32) uint32 {
	if db == nil {
		return userID
	}
	var game OFGame
	if err := db.Select("user_id", "bin_data").Where("user_id = ?", userID).First(&game).Error; err != nil {
		return userID
	}
	var identity struct {
		Progress *struct {
			SourceUID uint32 `json:"sourceUid"`
		} `json:"capturedProgress"`
	}
	if json.Unmarshal(game.BinData, &identity) == nil && identity.Progress != nil && identity.Progress.SourceUID != 0 {
		return identity.Progress.SourceUID
	}
	return userID
}

func ResolveRestoredPlayerLabel(label uint32) uint32 {
	if userID := RestoredUserID(label); userID != 0 {
		return userID
	}
	return label
}

func RestoredUserID(label uint32) uint32 {
	if db != nil {
		var user OFUser
		if err := db.Where("sdk_uid = ?", label).Limit(1).Find(&user).Error; err == nil && user.UserId != 0 && RestoredPlayerLabel(user.UserId) == label {
			return user.UserId
		}
	}
	return 0
}
