package gdconf

import "fmt"

type ReferralTask struct {
	ID, Previous uint32
	Rewards      []ActivityReward
}
type ReferralDefinition struct {
	Tasks   []ReferralTask
	Binding []ActivityReward
}

func (c *ActivityCatalog) loadReferrals(dir string) error {
	type it struct {
		AchieveID, CompleteID        uint32
		ActivityInvitePoolRewardItem []ActivityReward
	}
	groups, e := readActivityRows[struct {
		ID                          uint32
		ActivityInviteQuestPoolItem []it
	}](dir, "ActivityInvite", "ActivityInviteQuest")
	if e != nil {
		return e
	}
	byGroup := map[uint32][]ReferralTask{}
	for _, g := range groups {
		for _, t := range g.ActivityInviteQuestPoolItem {
			byGroup[g.ID] = append(byGroup[g.ID], ReferralTask{t.AchieveID, t.CompleteID, t.ActivityInvitePoolRewardItem})
		}
	}
	inv, e := readActivityRows[struct {
		ID, InvitorQuestGroup uint32
		ActivityInviteItem    []ActivityReward
	}](dir, "ActivityInvite", "ActivityInvite")
	if e != nil {
		return e
	}
	c.Referrals = map[uint32]ReferralDefinition{}
	for _, v := range inv {
		tasks := byGroup[v.InvitorQuestGroup]
		if len(tasks) == 0 {
			return fmt.Errorf("missing invitation tasks %d", v.ID)
		}
		c.Referrals[v.ID] = ReferralDefinition{tasks, v.ActivityInviteItem}
	}
	gifts, e := readActivityRows[struct {
		ID                   uint32
		HomecomingRewardItem []ActivityReward
	}](dir, "InteractionActivity", "HomecomingReward")
	if e != nil {
		return e
	}
	byGift := map[uint32][]ActivityReward{}
	for _, g := range gifts {
		byGift[g.ID] = g.HomecomingRewardItem
	}
	type rt struct {
		AchieveConditionID       uint32
		RecallActivityRewardItem []ActivityReward
	}
	rec, e := readActivityRows[struct {
		ID, RelationID     uint32
		RecallActivityItem []rt
	}](dir, "InteractionActivity", "RecallActivity")
	if e != nil {
		return e
	}
	for _, v := range rec {
		var tasks []ReferralTask
		for _, t := range v.RecallActivityItem {
			tasks = append(tasks, ReferralTask{t.AchieveConditionID, 0, t.RecallActivityRewardItem})
		}
		c.Referrals[v.ID] = ReferralDefinition{tasks, byGift[v.RelationID]}
	}
	return nil
}
func (c *ActivityCatalog) RelatedActivity(row ActivityDefinition, kind int32) (ActivityDefinition, bool) {
	for _, r := range c.Instances {
		if r.NewActivityType == kind && r.OpeningTime == row.OpeningTime && r.ClosingTime == row.ClosingTime {
			return r, true
		}
	}
	return ActivityDefinition{}, false
}
