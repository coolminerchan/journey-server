package db

import (
	"errors"
	"gorm.io/gorm"
	"gucooing/lolo/protocol/proto"
)

// Promote only mutually observed imported edges. Any newer edge or block wins.
func CommitFriendGift(sender, friend, previous, points uint32, archived [2]*OFFriend, before, raw []byte) error {
	if sender == 0 || friend == 0 || sender == friend || len(raw) == 0 || points <= previous {
		return errors.New("invalid friendship update")
	}
	return PersistAndWait(sender, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			var blocks int64
			if err := tx.Model(&OFFriendBlack{}).Where("(user_id=? AND black_id=?) OR (user_id=? AND black_id=?)", sender, friend, friend, sender).Count(&blocks).Error; err != nil {
				return err
			}
			if blocks != 0 {
				return errors.New("friendship was blocked")
			}
			var rows []OFFriend
			if err := tx.Where("(user_id=? AND friend_id=?) OR (user_id=? AND friend_id=?)", sender, friend, friend, sender).Find(&rows).Error; err != nil {
				return err
			}
			if len(rows) == 0 && archived[0] != nil && archived[1] != nil {
				for _, edge := range archived {
					if err := tx.Create(edge).Error; err != nil {
						return err
					}
					rows = append(rows, *edge)
				}
			}
			if len(rows) != 2 || rows[0].Status != proto.FriendStatus_FriendStatus_Friend || rows[1].Status != proto.FriendStatus_FriendStatus_Friend || max(rows[0].FriendIntimacy, rows[1].FriendIntimacy) != previous {
				return errors.New("friendship changed")
			}
			for _, row := range rows {
				if err := tx.Model(&row).Update("friend_intimacy", points).Error; err != nil {
					return err
				}
			}
			return updateRewardSave(tx, sender, before, raw)
		})
	})
}
