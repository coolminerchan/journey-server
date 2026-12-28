package gdconf

import "time"

// One client target per equivalence group, even if several historical
// promotions are selected at once. The original four corrected targets
// and the two intact links retain their IDs. "edition" is the historical
// row matching each promotion, not an instruction to open a future pool.
type promotionLink struct {
	target, edition, icon, character int32
}

var poolRoutes = map[int32]promotionLink{
	5084:      {3016, 3016, 3016, 201003},
	260212030: {3019, 3019, 3019, 401005},
	260430030: {3008, 103008, 3008, 401003},
	260514030: {3010, 103010, 3010, 403004},
	260715030: {3022, 3022, 3022, 301003},
	260715031: {3019, 103019, 3019, 401005},
	260715032: {3021, 103021, 3021, 302004},
	260715033: {3001, 203009, 3001, 101003},
	260715034: {3002, 203012, 3002, 201002},
	260715035: {3003, 203014, 3003, 402002},
	260715036: {103015, 203015, 3004, 301004},
	260715037: {3016, 103016, 3016, 201003},
	260730030: {103017, 203017, 3006, 302003},
	260730031: {103018, 203018, 3007, 101004},
	260730032: {3008, 203008, 3008, 401003},
	260730033: {3010, 203010, 3010, 403004},
	260730034: {3011, 203011, 3011, 401002},
	260730035: {3013, 203013, 3013, 202004},
	260730036: {3016, 203016, 3016, 201003},
	260730037: {3019, 203019, 3019, 401005},
	260730038: {3021, 203021, 3021, 302004},
	260815030: {3023, 3023, 3023, 202002},
}

// The client has only one destination per button and the list intentionally
// collapses identical reruns. Use exactly the same grouping as indexBanners,
// never a character-only match. This affects the visible ID only: callers
// still check release times, and purchases and histories use the old IDs.
func (g *Gacha) promotedBanners(c *ActivityCatalog, p *ActivityPolicy, now time.Time) map[int32]bool {
	var prefer map[int32]bool
	if c == nil || p == nil {
		return nil
	}
	for _, id := range p.Activities {
		link, ok := poolRoutes[int32(id)]
		if !ok {
			continue
		}
		r := c.Instances[id]
		if r.ID != id || r.NewActivityType != 5 || r.ActivityID != 1 || r.TextID != id ||
			!c.archivePanel(r) || !p.AvailableAt(r, now) {
			continue
		}
		target := g.GachaDatas[uint32(link.target)]
		historical := g.GachaDatas[uint32(link.edition)]
		if target == nil || target.Conf == nil || historical == nil || historical.Conf == nil ||
			target.Conf.ID != link.target || historical.Conf.ID != link.edition {
			continue
		}
		if historical.Conf.OpeningTime == "" || historical.Conf.OpeningTime > r.OpeningTime ||
			historical.Conf.ClosingTime != r.ClosingTime || r.OpeningTime > r.ClosingTime {
			continue
		}
		x := target.Conf
		if x.NewUIGachaType != 3 || x.IconID != link.icon || x.TextID != link.icon ||
			x.CharacterID1 != link.character && !(link.target == 3023 && x.CharacterID1 == 0) ||
			x.BigGuaranteePoolID != link.icon || target.BigPool == nil || target.BigPool.ID != link.icon ||
			len(target.BigPool.Items) != 1 || target.BigPool.Items[0].GetItemID() != link.character {
			continue
		}
		// rerunIDs is constructed once from the complete row, excluding
		// only its index, dates, and ID. Optional and capped rows are excluded.
		equivalent := false
		for _, member := range target.rerunIDs {
			if member == uint32(link.edition) {
				equivalent = true
				break
			}
		}
		if !equivalent {
			continue
		}
		if prefer == nil {
			prefer = make(map[int32]bool)
		}
		prefer[link.target] = true
	}
	return prefer
}
