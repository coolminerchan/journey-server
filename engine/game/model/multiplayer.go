package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"time"
)

type MultiplayerProgress struct {
	CoinClock  int64             `json:"coinClock,omitempty"`
	CoinDay    string            `json:"coinDay,omitempty"`
	Recovered  uint32            `json:"recovered,omitempty"`
	DayScores  map[string]uint32 `json:"dayScores,omitempty"`
	WeekScores map[string]uint32 `json:"weekScores,omitempty"`
	Rooms      map[string]bool   `json:"rooms,omitempty"`
}

func (s *Player) MPProgress() *MultiplayerProgress {
	if s.Multiplayer == nil {
		s.Multiplayer = &MultiplayerProgress{}
	}
	return s.Multiplayer
}
func mpWeek(now time.Time) string { return giftWeek(now) }
func (s *Player) MPRewardRemaining(now time.Time) (uint32, uint32) {
	c := gdconf.GetMultiplayer()
	if c == nil {
		return 0, 0
	}
	p := s.MPProgress()
	return c.Rewards.Daily - min(c.Rewards.Daily, p.DayScores[ActivityDay(now)]), c.Rewards.Weekly - min(c.Rewards.Weekly, p.WeekScores[mpWeek(now)])
}
func (s *Player) MPSettle(key string, star uint32, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	c := gdconf.GetMultiplayer()
	if c == nil || key == "" || star > 3 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	p := s.MPProgress()
	if p.Rooms[key] {
		return nil, nil, 1
	}
	if len(p.Rooms) > 4096 {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	day, week := s.MPRewardRemaining(now)
	n := min(star*c.Rewards.Units, day, week)
	rewards := []gdconf.ActivityReward{}
	if n > 0 {
		rewards = append(rewards, gdconf.ActivityReward{ItemID: c.Rewards.ItemID, ItemNum: int64(n)})
	}
	return s.ActivityTransaction(nil, rewards, func(q *Player) proto.StatusCode {
		p := q.MPProgress()
		if p.Rooms == nil {
			p.Rooms = map[string]bool{}
		}
		if p.DayScores == nil {
			p.DayScores = map[string]uint32{}
		}
		if p.WeekScores == nil {
			p.WeekScores = map[string]uint32{}
		}
		p.Rooms[key] = true
		p.DayScores[ActivityDay(now)] += n
		p.WeekScores[mpWeek(now)] += n
		return 1
	})
}

// Start the clock on first use. Old empty wallets do not receive an invented
// initial balance; elapsed three-hour intervals recover up to six per day.
func (s *Player) MPRecoverCoins(now time.Time) ([]*proto.ItemDetail, proto.StatusCode) {
	if !gdconf.MultiplayerGlobalsSupported() {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	p := s.MPProgress()
	day := ActivityDay(now)
	if p.CoinClock == 0 {
		p.CoinClock = now.Unix()
		p.CoinDay = day
		return nil, 1
	}
	if p.CoinDay != day {
		p.CoinDay = day
		p.Recovered = 0
	}
	elapsed := (now.Unix() - p.CoinClock) / 10800
	if elapsed <= 0 {
		return nil, 1
	}
	p.CoinClock += elapsed * 10800
	balance := int64(0)
	if item := s.GetItemModel().GetItemBaseInfo(117); item != nil {
		balance = item.Num
	}
	room := int64(6) - min(int64(6), max(int64(0), balance))
	n := min(elapsed, room, int64(6-min(uint32(6), p.Recovered)))
	if n <= 0 {
		return nil, 1
	}
	_, changed, code := s.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: 117, ItemNum: n}}, func(q *Player) proto.StatusCode { q.MPProgress().Recovered += uint32(n); return 1 })
	return changed, code
}
