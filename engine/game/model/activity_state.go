package model

import "gucooing/lolo/protocol/proto"

type ActivityModel struct {
	PassArchives map[uint32]map[string]*ActivityPeriod `json:"passArchives,omitempty"`
	LastLoginDay string                                `json:"lastLoginDay,omitempty"`
	Periods      map[uint32]*ActivityPeriod            `json:"periods,omitempty"`
	Counters     map[uint32]uint64                     `json:"counters,omitempty"`
}
type ActivityPeriod struct {
	SeasonKey               string                       `json:"seasonKey,omitempty"`
	EndsAt                  int64                        `json:"endsAt,omitempty"`
	GiftStaged              bool                         `json:"giftStaged,omitempty"`
	WishText                string                       `json:"wishText,omitempty"`
	Started                 int64                        `json:"started"`
	LastLoginDay            string                       `json:"lastLoginDay,omitempty"`
	LoginDays               uint32                       `json:"loginDays,omitempty"`
	Claims                  map[string]bool              `json:"claims,omitempty"`
	CounterBases            map[string]uint64            `json:"counterBases,omitempty"`
	TaskCounters            map[string]uint64            `json:"taskCounters,omitempty"`
	PassExp                 uint32                       `json:"passExp,omitempty"`
	Week                    string                       `json:"week,omitempty"`
	WeekExp                 uint32                       `json:"weekExp,omitempty"`
	HasBuy                  bool                         `json:"hasBuy,omitempty"`
	TurntableUsed           map[uint32]uint32            `json:"turntableUsed,omitempty"`
	TurntableRemaining      map[uint32]int32             `json:"turntableRemaining,omitempty"`
	TurntableStarted        bool                         `json:"turntableStarted,omitempty"`
	TurntableSingleDiscount *bool                        `json:"turntableSingleDiscount,omitempty"`
	TurntableRecords        []*proto.TurntableDrawRecord `json:"turntableRecords,omitempty"`
}

func (p *ActivityPeriod) HasTurntableSingleDiscount() bool {
	if p.TurntableSingleDiscount != nil {
		return *p.TurntableSingleDiscount
	}
	// Old records may not distinguish a ten-draw from a used single offer.
	// Preserve their old closed projection instead of granting a new discount.
	return !p.TurntableStarted && len(p.TurntableRecords) == 0
}

func (s *Player) ActivityState() *ActivityModel {
	if s.Activities == nil {
		s.Activities = &ActivityModel{}
	}
	if s.Activities.Periods == nil {
		s.Activities.Periods = map[uint32]*ActivityPeriod{}
	}
	if s.Activities.Counters == nil {
		s.Activities.Counters = map[uint32]uint64{}
	}
	return s.Activities
}
func (s *Player) ActivityPeriod(id uint32) *ActivityPeriod {
	m := s.ActivityState()
	r := m.Periods[id]
	if r == nil {
		r = &ActivityPeriod{}
		m.Periods[id] = r
	}
	if r.Claims == nil {
		r.Claims = map[string]bool{}
	}
	if r.CounterBases == nil {
		r.CounterBases = map[string]uint64{}
	}
	if r.TaskCounters == nil {
		r.TaskCounters = map[string]uint64{}
	}
	if r.TurntableUsed == nil {
		r.TurntableUsed = map[uint32]uint32{}
	}
	return r
}
