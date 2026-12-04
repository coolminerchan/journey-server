package gdconf

import "time"

// A policy can reopen the original edition, or schedule a separately named
// edition. Use the same interval for every player, including late joiners.
func (p *ActivityPolicy) PassWindow(r ActivityDefinition) (int64, int64) {
	if p == nil || r.NewActivityType != 3 || r.ID != p.BattlePass || p.BattlePassMode != "new_season" {
		return 0, 0
	}
	start := p.BattlePassStart
	if start == 0 {
		start = p.ChangedAt
	}
	if p.BattlePassEnd != 0 {
		return start, p.BattlePassEnd
	}
	zone := time.FixedZone("UTC+8", 8*3600)
	opened, e1 := time.ParseInLocation(time.DateTime, r.OpeningTime, zone)
	closed, e2 := time.ParseInLocation(time.DateTime, r.ClosingTime, zone)
	if start == 0 {
		start = opened.Unix()
	}
	if e1 != nil || e2 != nil || !closed.After(opened) {
		return start, 0
	}
	return start, start + closed.Unix() - opened.Unix()
}
func (p *ActivityPolicy) AvailableAt(r ActivityDefinition, now time.Time) bool {
	if !p.Enabled(r.ID) {
		return false
	}
	start, end := p.PassWindow(r)
	return (start == 0 || now.Unix() >= start) && (end == 0 || now.Unix() <= end)
}
