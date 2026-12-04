package gdconf

import (
	"fmt"
	"gucooing/lolo/pkg/activitydata"
	"strings"
)

type SandbagSlot = activitydata.SandbagSlot
type SandbagTier = activitydata.SandbagTier
type SandbagDefinition = activitydata.SandbagDefinition

func loadSandbags(dir string) (map[uint32]SandbagDefinition, error) {
	rows, e := readActivityRows[SandbagDefinition](dir, "InteractionActivity", "ActivityInteraction")
	if e != nil {
		return nil, e
	}
	tiers, e := readActivityRows[struct {
		ID                     uint32
		FullServerActivityItem []SandbagTier
	}](dir, "InteractionActivity", "FullServerActivity")
	if e != nil {
		return nil, e
	}
	result := map[uint32]SandbagDefinition{}
	for _, r := range rows {
		if r.ObjectID == 0 || len(r.ActivityInteractionItem) == 0 {
			return nil, fmt.Errorf("invalid sandbag %d", r.ID)
		}
		seen := map[uint32]bool{}
		for _, s := range r.ActivityInteractionItem {
			if seen[s.Index] || s.Index == 0 || s.RewardPoolGroupID == 0 || s.OutputCeiling == 0 || s.ResetType > 1 {
				return nil, fmt.Errorf("invalid sandbag slot in %d", r.ID)
			}
			seen[s.Index] = true
		}
		r.Tiers = map[uint32]SandbagTier{}
		result[r.ID] = r
	}
	for _, set := range tiers {
		r, ok := result[set.ID]
		if !ok {
			return nil, fmt.Errorf("orphan sandbag tiers %d", set.ID)
		}
		for _, t := range set.FullServerActivityItem {
			if t.Index == 0 || len(t.FullServerActivityRewardItem) == 0 || t.CompletionCount < 0 || r.Tiers[t.Index].Index != 0 {
				return nil, fmt.Errorf("invalid sandbag tier")
			}
			r.Tiers[t.Index] = t
		}
	}
	return result, nil
}
func (p *ActivityPolicy) EventScope(id uint32) string {
	return fmt.Sprintf("%d/%s", id, p.EventEditions[id])
}
func (p *ActivityPolicy) validateEditions(c *ActivityCatalog) error {
	for id, start := range p.EventStarts {
		row, ok := c.Instances[id]
		if !ok || row.NewActivityType != 13 || start <= 0 || start > 253402300799 {
			return fmt.Errorf("invalid Koi activity start %d", id)
		}
	}
	for id, edition := range p.EventEditions {
		if _, ok := c.Instances[id]; !ok || edition == "" || len(edition) > 48 || strings.TrimSpace(edition) != edition || strings.ContainsAny(edition, "/\\\n\r\t") {
			return fmt.Errorf("invalid activity edition %d", id)
		}
	}
	return nil
}
