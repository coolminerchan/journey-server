package model

import (
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"math"
)

type GameplayLevel struct {
	Level uint32 `json:"level"`
	Exp   uint32 `json:"exp"`
}

func (s *Player) levelAfterRewards(rewards []LifeBalance) (*GameplayLevel, uint64, bool) {
	var amount uint64
	for _, r := range rewards {
		if r.Tag == 27 {
			if r.Count < 1 || uint64(r.Count) > math.MaxUint32-amount {
				return nil, 0, false
			}
			amount += uint64(r.Count)
		}
	}
	if amount == 0 {
		return nil, 0, true
	}
	var next GameplayLevel
	if s.GameplayLevel != nil {
		next = *s.GameplayLevel
	} else {
		if s.UserId == 0 {
			return nil, 0, false
		}
		basic, ok := db.GetGameBasic(s.UserId)
		if !ok {
			return nil, 0, false
		}
		next = GameplayLevel{Level: basic.Level, Exp: basic.Exp}
	}
	value := uint64(next.Exp) + amount
	if value > math.MaxUint32 {
		return nil, 0, false
	}
	for {
		level := gdconf.GetGameplayPlayerLevel(next.Level)
		if level == nil {
			return nil, 0, false
		}
		if level.NeedExp <= 0 || gdconf.GetGameplayPlayerLevel(next.Level+1) == nil {
			// No next configured level: discard overflow, including old
			// max-level experience left by earlier releases.
			amount -= min(amount, value)
			value = 0
			break
		}
		if value < uint64(level.NeedExp) {
			break
		}
		value -= uint64(level.NeedExp)
		next.Level++
	}
	next.Exp = uint32(value)
	return &next, amount, true
}

func (s *Player) NormalizeLevelCap(level, exp uint32) (uint32, uint32) {
	if s.GameplayLevel != nil {
		level, exp = s.GameplayLevel.Level, s.GameplayLevel.Exp
	}
	if cfg := gdconf.GetGameplayPlayerLevel(level); cfg != nil && gdconf.GetGameplayPlayerLevel(level+1) == nil {
		changed := exp != 0
		exp = 0
		for _, item := range s.GetItemModel().GetItemBaseMap() {
			if item.ItemType == 27 && item.Num != 0 {
				item.Num = 0
				changed = true
			}
		}
		if changed {
			s.GameplayLevel = &GameplayLevel{Level: level}
			s.SetActiveTime()
		}
	}
	return level, exp
}
func (s *Player) CurrentLevel(fallback uint32) uint32 {
	if s.GameplayLevel != nil {
		return s.GameplayLevel.Level
	}
	return fallback
}
