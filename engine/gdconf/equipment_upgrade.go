package gdconf

// The property group is part of the saved instance. Two copies of the same
// template can have different upgrade schedules.
func StrengthCosts(weapon bool, template, property, level uint32) (cost map[uint32]int64, maxed bool) {
	cost = map[uint32]int64{}
	add := func(id, count int32) bool {
		if id <= 0 || count <= 0 {
			return false
		}
		cost[uint32(id)] += int64(count)
		return true
	}
	if weapon {
		row := GetWeaponAllInfo(template)
		if row == nil || row.PropertyGroup[property] == nil {
			return nil, false
		}
		key := row.PropertyGroup[property].StrengthenID
		for _, rule := range cc.Excel.Weapon.all.GetWeaponStrengthen().GetDatas() {
			if rule.ID != key {
				continue
			}
			for _, stage := range rule.WeaponStrengthenGroupInfo {
				if stage.Level != int32(level) {
					continue
				}
				if stage.NeedGoldCount > 0 {
					add(101, stage.NeedGoldCount)
				}
				for _, m := range stage.WeaponStrengthNeedItem {
					if !add(m.NeedItemID, m.NeedItemCount) {
						return nil, false
					}
				}
				return cost, false
			}
			return nil, true
		}
	} else {
		row := GetArmorAllInfo(template)
		if row == nil || row.ArmorInfo == nil {
			return nil, false
		}
		var key int32
		for _, group := range cc.Excel.Armor.all.GetArmorProperty().GetDatas() {
			if group.ID == row.ArmorInfo.ArmorPropertyID {
				for _, part := range group.ArmorPropertyGroupInfo {
					if part.ArmorLevel == int32(property) {
						key = part.StrengthenID
						break
					}
				}
				break
			}
		}
		for _, rule := range cc.Excel.Armor.all.GetArmorStrengthen().GetDatas() {
			if key == 0 || rule.ID != key {
				continue
			}
			for _, stage := range rule.ArmorStrengthenGroupInfo {
				if stage.Level != int32(level) {
					continue
				}
				if stage.NeedGoldCount > 0 {
					add(101, stage.NeedGoldCount)
				}
				for _, m := range stage.ArmorStrengthNeedItem {
					if !add(m.NeedItemID, m.NeedItemCount) {
						return nil, false
					}
				}
				return cost, false
			}
			return nil, true
		}
	}
	return nil, false
}

func PosterStars(id uint32) map[uint32]bool {
	info := GetPosterAllInfo(id)
	if info == nil || info.PosterInfo == nil {
		return nil
	}
	for _, p := range cc.Excel.Poster.all.GetPosterProperty().GetDatas() {
		if p.ID != info.PosterInfo.PropertyID {
			continue
		}
		result := map[uint32]bool{}
		for _, s := range p.PosterPropertyGroupInfo {
			if s.Star > 0 {
				result[uint32(s.Star)] = true
			}
		}
		return result
	}
	return nil
}
