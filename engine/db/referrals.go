package db

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

type OFReferralPresence struct {
	Player                 uint32 `gorm:"primaryKey;autoIncrement:false"`
	LastVisit, ReturnUntil int64
	PaidOrders             uint32
}
type OFReferralCode struct {
	Scope    string `gorm:"primaryKey"`
	Owner    uint32 `gorm:"primaryKey;autoIncrement:false"`
	Activity uint32
	Code     string `gorm:"uniqueIndex"`
}
type OFReferralLink struct {
	Scope     string `gorm:"primaryKey;index:idx_ref_owner,priority:1"`
	Guest     uint32 `gorm:"primaryKey;autoIncrement:false"`
	Owner     uint32 `gorm:"index:idx_ref_owner,priority:2"`
	PriorPaid uint32
}
type OFReferralDay struct {
	Scope, Day string `gorm:"primaryKey"`
	Guest      uint32 `gorm:"primaryKey;autoIncrement:false"`
}
type OFReferralClaim struct {
	Scope        string `gorm:"primaryKey"`
	Player, Goal uint32 `gorm:"primaryKey;autoIncrement:false"`
}

func TrackReferralVisit(user, paid uint32, priorVisit int64, now time.Time, absence, duration time.Duration, login bool, scopes []string) error {
	if user == 0 {
		return errors.New("invalid referral player")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var p OFReferralPresence
		e := tx.Where("player=?", user).Take(&p).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			p.Player = user
			p.LastVisit = priorVisit
		} else if e != nil {
			return e
		}
		if login && p.LastVisit > 0 && now.Sub(time.Unix(p.LastVisit, 0)) >= absence {
			p.ReturnUntil = now.Add(duration).Unix()
		}
		p.LastVisit = max(p.LastVisit, now.Unix())
		p.PaidOrders = max(p.PaidOrders, paid)
		if e = tx.Save(&p).Error; e != nil {
			return e
		}
		if !login || len(scopes) == 0 {
			return nil
		}
		var links []OFReferralLink
		if e = tx.Where("guest=? AND scope IN ?", user, scopes).Find(&links).Error; e != nil {
			return e
		}
		for _, l := range links {
			if e = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&OFReferralDay{l.Scope, sandDay(now), user}).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
func ReferralReturning(user uint32, now time.Time) bool {
	var n int64
	return db != nil && db.Model(&OFReferralPresence{}).Where("player=? AND return_until>?", user, now.Unix()).Count(&n).Error == nil && n > 0
}
func ReferralCode(scope string, activity, owner uint32) (string, error) {
	var r OFReferralCode
	e := db.Where("scope=? AND owner=?", scope, owner).Take(&r).Error
	if e == nil {
		return r.Code, nil
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return "", e
	}
	for i := 0; i < 8; i++ {
		var b [5]byte
		if _, e = rand.Read(b[:]); e != nil {
			return "", e
		}
		r = OFReferralCode{scope, owner, activity, strings.ToUpper(hex.EncodeToString(b[:]))}
		result := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&r)
		if result.Error != nil {
			return "", result.Error
		}
		if result.RowsAffected == 1 {
			return r.Code, nil
		}
		if db.Where("scope=? AND owner=?", scope, owner).Take(&r).Error == nil {
			return r.Code, nil
		}
	}
	return "", errors.New("cannot allocate invitation code")
}
func FindReferralCode(value string) (OFReferralCode, bool) {
	var c OFReferralCode
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) != 10 {
		return c, false
	}
	e := db.Where("code=?", value).Take(&c).Error
	return c, e == nil
}

type ReferralState struct {
	Counts   map[int32]uint64
	Rewarded []uint32
	Bound    bool
}

func ReferralView(player uint32, scope, combatScope string, now time.Time) (ReferralState, error) {
	s := ReferralState{Counts: map[int32]uint64{}}
	var v struct{ Total, Levelled, Paid, Days int64 }
	if e := db.Raw("SELECT count(*) AS total, coalesce(sum(CASE WHEN b.level>=3 THEN 1 ELSE 0 END),0) AS levelled, coalesce(sum(CASE WHEN p.paid_orders>l.prior_paid THEN 1 ELSE 0 END),0) AS paid FROM of_referral_link l LEFT JOIN of_game_basic b ON b.user_id=l.guest LEFT JOIN of_referral_presence p ON p.player=l.guest WHERE l.scope=? AND l.owner=?", scope, player).Scan(&v).Error; e != nil {
		return s, e
	}
	var days int64
	if e := db.Raw("SELECT count(*) FROM of_referral_day d JOIN of_referral_link l ON l.scope=d.scope AND l.guest=d.guest WHERE l.scope=? AND l.owner=?", scope, player).Scan(&days).Error; e != nil {
		return s, e
	}
	s.Counts[170], s.Counts[171], s.Counts[173], s.Counts[185], s.Counts[186] = uint64(v.Total), uint64(v.Levelled), uint64(v.Paid), uint64(v.Total), uint64(days)
	var linked int64
	if e := db.Model(&OFReferralLink{}).Where("scope=? AND guest=?", scope, player).Count(&linked).Error; e != nil {
		return s, e
	}
	s.Bound = linked != 0
	if combatScope != "" {
		var hits, dayCount int64
		if e := db.Model(&OFSandbagHits{}).Where("scope=? AND player=?", combatScope, player).Select("coalesce(sum(hits),0)").Scan(&hits).Error; e != nil {
			return s, e
		}
		if e := db.Model(&OFSandbagDay{}).Where("scope=? AND player=?", combatScope, player).Count(&dayCount).Error; e != nil {
			return s, e
		}
		s.Counts[183], s.Counts[184] = uint64(hits), uint64(dayCount)
		if ReferralReturning(player, now) {
			s.Counts[82] = 1
		}
	}
	e := db.Model(&OFReferralClaim{}).Where("scope=? AND player=?", scope, player).Order("goal").Pluck("goal", &s.Rewarded).Error
	return s, e
}
func CommitReferral(user uint32, scope string, owner, priorPaid, goal uint32, now time.Time, before, after []byte) error {
	return PersistAndWait(user, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if goal == 0 {
				if owner == 0 || owner == user {
					return errors.New("invalid invitation")
				}
				if e := tx.Create(&OFReferralLink{scope, user, owner, priorPaid}).Error; e != nil {
					return e
				}
				if e := tx.Create(&OFReferralDay{scope, sandDay(now), user}).Error; e != nil {
					return e
				}
			} else {
				if e := tx.Create(&OFReferralClaim{scope, user, goal}).Error; e != nil {
					return e
				}
			}
			return updateRewardSave(tx, user, before, after)
		})
	})
}
