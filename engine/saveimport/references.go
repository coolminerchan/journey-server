package saveimport

import (
	"fmt"
	"gucooing/lolo/game/model"
	"sort"
)

func missingReferences(player *model.Player) []string {
	missing := map[string]bool{}
	if player.Item == nil || player.Character == nil {
		return []string{"缺少角色或装备模块"}
	}
	if len(player.Character.CharacterMap) == 0 {
		missing["没有可用的角色数据"] = true
	}
	if player.Team == nil || player.Team.TeamInfo == nil {
		missing["缺少可用队伍数据"] = true
	} else {
		team := player.Team.TeamInfo
		for _, id := range []uint32{team.Char1, team.Char2, team.Char3} {
			if id != 0 && player.Character.CharacterMap[id] == nil {
				missing[fmt.Sprintf("队伍角色 %d 不存在", id)] = true
			}
		}
	}
	weapon := func(id uint32) {
		if id != 0 && player.Item.ItemWeaponMap[id] == nil {
			missing[fmt.Sprintf("武器实例 %d", id)] = true
		}
	}
	for _, c := range player.Character.CharacterMap {
		if c == nil {
			continue
		}
		checkWornOutfit(player, c, missing)
		weapon(c.GatherWeapon)
		weapon(c.MpGameWeapon)
		for _, preset := range c.EquipmentPresetList {
			if preset == nil {
				continue
			}
			weapon(preset.WeaponInstanceId)
			for _, v := range preset.Armors {
				if v != nil && v.InstanceId != 0 && player.Item.ItemArmorMap[v.InstanceId] == nil {
					missing[fmt.Sprintf("护甲实例 %d", v.InstanceId)] = true
				}
			}
			for _, v := range preset.Posters {
				if v != nil && v.InstanceId != 0 && player.Item.ItemPosterMap[v.InstanceId] == nil {
					missing[fmt.Sprintf("海报实例 %d", v.InstanceId)] = true
				}
			}
		}
		if a := c.CharacterAppearance; a != nil {
			for _, id := range []uint32{a.InsectNetInstanceId, a.LoggingAxeInstanceId, a.WaterBottleInstanceId, a.MiningHammerInstanceId, a.CollectionGlovesInstanceId, a.FishingRodInstanceId, a.ShovelInstanceId} {
				weapon(id)
			}
		}
	}
	result := make([]string, 0, len(missing))
	for value := range missing {
		result = append(result, "未找到引用的"+value)
	}
	sort.Strings(result)
	if len(result) > 20 {
		result = append(result[:20], fmt.Sprintf("另有 %d 项缺少引用，需补齐备份", len(result)-20))
	}
	return result
}
