package db

import "database/sql"

// ReadHomeLayoutForGrant never creates a home for a user who has not visited one.
func ReadHomeLayoutForGrant(owner uint32) ([]byte, error) {
	var raw []byte
	row := db.Model(&OFHome{}).Select("garden_furniture_info_map").Where("user_id = ? AND scene_id = ?", owner, 9999).Row()
	err := row.Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return raw, err
}
