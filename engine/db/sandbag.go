package db

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gucooing/lolo/pkg/activitydata"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"time"
)

type OFSandbagDay struct {
	Scope, Day string `gorm:"primaryKey"`
	Player     uint32 `gorm:"primaryKey;autoIncrement:false"`
}
type OFSandbagHits struct {
	Scope  string `gorm:"primaryKey"`
	Player uint32 `gorm:"primaryKey;autoIncrement:false"`
	Hits   int64
}
type OFSandbagBox struct {
	Seq                  uint32 `gorm:"primaryKey;autoIncrement"`
	Scope                string `gorm:"index:idx_sand_boxes,priority:1"`
	Player               uint32 `gorm:"index:idx_sand_boxes,priority:2"`
	Slot, PoolID, ItemID uint32
	Num                  int64
	Created              int64
	Day                  string
	Used                 bool
}
type OFSandbagClaim struct {
	Scope        string `gorm:"primaryKey"`
	Player, Tier uint32 `gorm:"primaryKey;autoIncrement:false"`
}

func (b OFSandbagBox) wire() *proto.PlayerActivityDailyBox {
	return &proto.PlayerActivityDailyBox{Seq: b.Seq, ItemId: b.ItemID, Num: b.Num, UseStatus: b.Used, CreateTime: b.Created, PoolId: b.PoolID}
}
func sandDay(now time.Time) string {
	return now.In(time.FixedZone("CST", 8*3600)).Add(-5 * time.Hour).Format(time.DateOnly)
}
func sandTotal(tx *gorm.DB, scope string) (int64, error) {
	var n int64
	e := tx.Model(&OFSandbagHits{}).Where("scope=?", scope).Select("coalesce(sum(hits),0)").Scan(&n).Error
	return n, e
}
func ReadSandbag(player, id uint32, scope string, now time.Time) (*proto.PlayerActivitySandbag, error) {
	out := &proto.PlayerActivitySandbag{ActivityId: id}
	if db == nil {
		return nil, errors.New("event database unavailable")
	}
	e := db.Transaction(func(tx *gorm.DB) error {
		var err error
		out.ServerProgress, err = sandTotal(tx, scope)
		if err != nil {
			return err
		}
		if err = tx.Model(&OFSandbagClaim{}).Where("scope=? AND player=?", scope, player).Order("tier").Pluck("tier", &out.ServerReward).Error; err != nil {
			return err
		}
		var boxes []OFSandbagBox
		if err = tx.Where("scope=? AND player=? AND (used=? OR day=?)", scope, player, false, sandDay(now)).Order("seq").Find(&boxes).Error; err != nil {
			return err
		}
		for _, b := range boxes {
			out.BoxList = append(out.BoxList, b.wire())
		}
		return nil
	})
	return out, e
}
func RecordSandbagHit(user uint32, scope string, count uint32, slots []activitydata.SandbagSlot, now time.Time, roll func(pool uint32) (activitydata.ActivityReward, error)) ([]*proto.PlayerActivityDailyBox, error) {
	if user == 0 || count < 1 || count > 100 {
		return nil, errors.New("invalid hit")
	}
	day := sandDay(now)
	var boxes []*proto.PlayerActivityDailyBox
	e := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&OFSandbagDay{scope, day, user}).Error; e != nil {
			return e
		}
		meter := OFSandbagHits{scope, user, int64(count)}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}, {Name: "player"}}, DoUpdates: clause.Assignments(map[string]any{"hits": gorm.Expr("hits+?", count)})}).Create(&meter).Error; err != nil {
			return err
		}
		var usage []struct {
			Slot         uint32
			Total, Today int
		}
		if err := tx.Model(&OFSandbagBox{}).Select("slot, count(*) as total, sum(case when day=? then 1 else 0 end) as today", day).Where("scope=? AND player=?", scope, user).Group("slot").Scan(&usage).Error; err != nil {
			return err
		}
		remaining := map[uint32]int{}
		for _, slot := range slots {
			remaining[slot.Index] = int(slot.OutputCeiling)
			for _, u := range usage {
				if u.Slot == slot.Index {
					if slot.ResetType == 1 {
						remaining[slot.Index] -= u.Today
					} else {
						remaining[slot.Index] -= u.Total
					}
					break
				}
			}
		}
		for i := uint32(0); i < count; i++ {
			var eligible []activitydata.SandbagSlot
			for _, slot := range slots {
				if remaining[slot.Index] > 0 {
					eligible = append(eligible, slot)
				}
			}
			if len(eligible) == 0 {
				break
			}
			slot := eligible[rand.IntN(len(eligible))]
			reward, err := roll(slot.RewardPoolGroupID)
			if err != nil {
				return err
			}
			if reward.ItemID == 0 || reward.ItemNum <= 0 {
				return errors.New("invalid sandbag drop")
			}
			b := OFSandbagBox{Scope: scope, Player: user, Slot: slot.Index, PoolID: slot.RewardPoolGroupID, ItemID: reward.ItemID, Num: reward.ItemNum, Day: day, Created: now.Unix()}
			if err = tx.Create(&b).Error; err != nil {
				return err
			}
			remaining[slot.Index]--
			boxes = append(boxes, b.wire())
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	return boxes, nil
}
func PlanSandbagRewards(user uint32, scope string, ids []uint32, tiers bool, c activitydata.SandbagDefinition) ([]activitydata.ActivityReward, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, errors.New("invalid reward selection")
	}
	var rewards []activitydata.ActivityReward
	seen := map[uint32]bool{}
	for _, id := range ids {
		if id == 0 || seen[id] {
			return nil, errors.New("invalid reward selection")
		}
		seen[id] = true
	}
	if tiers {
		total, e := sandTotal(db, scope)
		if e != nil {
			return nil, e
		}
		for _, id := range ids {
			tier, ok := c.Tiers[id]
			if !ok || total < tier.CompletionCount {
				return nil, errors.New("event milestone unavailable")
			}
			rewards = append(rewards, tier.FullServerActivityRewardItem...)
		}
	} else {
		var boxes []OFSandbagBox
		if e := db.Where("scope=? AND player=? AND used=? AND seq IN ?", scope, user, false, ids).Find(&boxes).Error; e != nil {
			return nil, e
		}
		if len(boxes) != len(ids) {
			return nil, errors.New("box unavailable")
		}
		for _, box := range boxes {
			rewards = append(rewards, activitydata.ActivityReward{ItemID: box.ItemID, ItemNum: box.Num})
		}
	}
	return rewards, nil
}
func CommitSandbagClaim(user uint32, scope string, ids []uint32, tiers bool, before, after []byte) error {
	return PersistAndWait(user, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if tiers {
				for _, id := range ids {
					if e := tx.Create(&OFSandbagClaim{scope, user, id}).Error; e != nil {
						return e
					}
				}
			} else {
				r := tx.Model(&OFSandbagBox{}).Where("scope=? AND player=? AND used=? AND seq IN ?", scope, user, false, ids).Update("used", true)
				if r.Error != nil {
					return r.Error
				}
				if r.RowsAffected != int64(len(ids)) {
					return fmt.Errorf("box already claimed")
				}
			}
			return updateRewardSave(tx, user, before, after)
		})
	})
}
