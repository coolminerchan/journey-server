package model

import (
	"gucooing/lolo/gdconf"
)

// Select a saved edition by key. Switching back to an edition restores its XP
// and receipts together, including the unkeyed edition from previous saves.
func (s *Player) selectPassSeason(id uint32, key string) *ActivityPeriod {
	m := s.ActivityState()
	current := s.ActivityPeriod(id)
	if key == "" || current.SeasonKey == key {
		return current
	}
	if m.PassArchives == nil {
		m.PassArchives = map[uint32]map[string]*ActivityPeriod{}
	}
	history := m.PassArchives[id]
	if history == nil {
		history = map[string]*ActivityPeriod{}
		m.PassArchives[id] = history
	}
	history[current.SeasonKey] = current
	next := history[key]
	delete(history, key)
	if next == nil {
		next = &ActivityPeriod{SeasonKey: key}
	}
	m.Periods[id] = next
	s.ActivityDirty = true
	return s.ActivityPeriod(id)
}

func (s *Player) preparePassSeason(r gdconf.ActivityDefinition, policy *gdconf.ActivityPolicy) *ActivityPeriod {
	p := s.ActivityPeriod(r.ID)
	if r.NewActivityType == 3 {
		if policy.BattlePassMode == "new_season" {
			p = s.selectPassSeason(r.ID, policy.BattlePassSeasonKey)
			p.Started, p.EndsAt = policy.PassWindow(r)
		} else {
			p.EndsAt = 0
		}
	}
	return p
}
