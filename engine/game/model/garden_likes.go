package model

import (
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"math"
	"time"
)

func GardenDay(now time.Time) string {
	return now.In(time.FixedZone("Game", 8*3600)).Format("2006-01-02")
}
func (s *Player) GardenLikeLimit() uint32 {
	base := uint32(10)
	if c := gdconf.GetLifeUtilityConfig(); c != nil {
		base = c.Likes
	}
	bonus := s.LifeSkillEffect(3, 20)
	if math.IsNaN(bonus) || math.IsInf(bonus, 0) || bonus < 0 || bonus > 1000 {
		return base
	}
	return base + uint32(bonus)
}
func (s *Player) GardenLikesLeft(now time.Time) uint32 {
	used, err := db.GardenLikesUsed(s.UserId, GardenDay(now))
	if err != nil {
		return 0
	}
	limit := s.GardenLikeLimit()
	if used >= limit {
		return 0
	}
	return limit - used
}
func (s *SceneGardenData) TotalLikes() int64 {
	if s.UserId < PrivateChannelStart {
		return s.LikesNum
	}
	extra, err := db.GardenLikeAdded(s.UserId)
	if err != nil || extra < 0 {
		return s.LikesNum
	}
	if s.LikesNum > math.MaxInt64-extra {
		return math.MaxInt64
	}
	return s.LikesNum + extra
}
