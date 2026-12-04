package gdconf

// A configured blessing node is a fixed exchange, separate from random combat
// drops. Qualify its exact Life template against the same asset evidence, while
// keeping WeaponRewardAllowed unchanged for every ordinary/random grant.
func BlessingLifeWeaponAllowed(defID, nodeID, weaponID uint32) bool {
	c := cc
	if c == nil || c.WeaponRewards == nil || c.Excel == nil || c.Excel.Weapon == nil || c.Excel.Item == nil {
		return false
	}
	catalog := GetActivityCatalog()
	if catalog == nil {
		return false
	}
	page, ok := catalog.BlessPages[defID]
	if !ok {
		return false
	}
	bound := false
	for _, node := range page.BlessingTreeInfoGroupInfo {
		if node.BoxID == nodeID && node.RewardItemID == weaponID && node.RewardItemCount == 1 && node.ItemID > 0 && node.ItemCount > 0 {
			bound = true
		}
	}
	if !bound {
		return false
	}
	weapon, item := c.Excel.Weapon.WeaponAllMap[weaponID], c.Excel.Item.ItemMap[weaponID]
	if weapon == nil || weapon.WeaponInfo == nil || item == nil || item.NewBagItemTag != 2 || weapon.WeaponInfo.ItemID != int32(weaponID) || weapon.WeaponInfo.NewWeaponSystemType != 6 || weapon.PropertyGroup[1] == nil {
		return false
	}
	group := weapon.PropertyGroup[1]
	if group.MinLevel < 1 || group.MaxLevel < group.MinLevel {
		return false
	}
	evidence, ok := c.WeaponRewards.Templates[weaponID]
	if !ok || evidence.WeaponID != weaponID || !evidence.Canonical || evidence.NormalCombat || evidence.Eligible || !evidence.Name || !evidence.Description || !evidence.Icon || !evidence.Model {
		return false
	}
	for _, reason := range evidence.Reasons {
		if reason != "normal_combat" {
			return false
		}
	}
	return true
}
