package db

import (
	"gucooing/lolo/protocol/proto"
	"time"
)

type RankCandidate struct {
	UserId, HideValue uint32
	UpdatedAt         time.Time
}

func RankCandidates(filter []uint32) ([]RankCandidate, error) {
	basic := db.NamingStrategy.TableName("OFGameBasic")
	game := db.NamingStrategy.TableName("OFGame")
	q := db.Table(game + " AS saves").Joins("JOIN " + basic + " AS profile ON profile.user_id=saves.user_id").Select("saves.user_id,saves.updated_at,profile.hide_value")
	if filter != nil {
		q = q.Where("saves.user_id IN ?", filter)
	}
	var rows []RankCandidate
	err := q.Order("saves.user_id").Scan(&rows).Error
	return rows, err
}

// Mutual links only. Old databases can have a one-way friend row or a stale
// reciprocal row alongside a block. Neither is a leaderboard audience.
func MutualFriendIDs(user uint32) ([]uint32, error) {
	reverse := db.Model(&OFFriend{}).Select("user_id").Where("friend_id = ? AND status = ?", user, proto.FriendStatus_FriendStatus_Friend)
	blocked := db.Model(&OFFriendBlack{}).Select("black_id").Where("user_id = ?", user)
	blocking := db.Model(&OFFriendBlack{}).Select("user_id").Where("black_id = ?", user)
	var ids []uint32
	err := db.Model(&OFFriend{}).Where("user_id = ? AND friend_id <> ? AND status = ?", user, user, proto.FriendStatus_FriendStatus_Friend).Where("friend_id IN (?) AND friend_id NOT IN (?) AND friend_id NOT IN (?)", reverse, blocked, blocking).Order("friend_id").Pluck("friend_id", &ids).Error
	return ids, err
}
