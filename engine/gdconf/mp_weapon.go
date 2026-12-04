package gdconf

// Multiplayer tools are fixed runtime equipment, separate from combat loot.
// Only these two shipped system8/type20 templates have verified client assets.
func MPWeaponAllowed(id uint32) bool {
	if id != 1019001 && id != 1019011 || cc == nil || cc.WeaponRewards == nil || GetMultiplayer() == nil {
		return false
	}
	w, item := GetWeaponAllInfo(id), GetItemConfigure(id)
	if w == nil || w.WeaponInfo == nil || item == nil || item.NewBagItemTag != 2 || uint32(w.WeaponInfo.ItemID) != id || w.WeaponInfo.NewWeaponSystemType != 8 || w.WeaponInfo.NewWeaponType != 20 || w.PropertyGroup[1] == nil {
		return false
	}
	p := w.PropertyGroup[1]
	if p.MinLevel < 1 || p.MaxLevel < p.MinLevel {
		return false
	}
	e, ok := cc.WeaponRewards.Templates[id]
	if !ok || e.WeaponID != id || !e.Canonical || e.NormalCombat || e.Eligible || !e.Name || !e.Description || !e.Icon || !e.Model {
		return false
	}
	for _, reason := range e.Reasons {
		if reason != "normal_combat" {
			return false
		}
	}
	return true
}
