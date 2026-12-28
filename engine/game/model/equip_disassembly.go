package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
)

func (s *Player) equipmentReferenced(id uint32, weapon bool) bool {
	if s.Character == nil {
		return false
	}
	for _, char := range s.Character.CharacterMap {
		if char == nil {
			continue
		}
		if weapon && char.GatherWeapon == id {
			return true
		}
		for _, preset := range char.EquipmentPresetList {
			if preset == nil {
				continue
			}
			if weapon && preset.WeaponInstanceId == id {
				return true
			}
			if !weapon {
				for _, armor := range preset.Armors {
					if armor != nil && armor.InstanceId == id {
						return true
					}
				}
			}
		}
	}
	return false
}

func (s *Player) DisassembleEquipment(weapons, armors []uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if len(weapons)+len(armors) == 0 || len(weapons)+len(armors) > 100 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		seen := map[uint32]bool{}
		rewards := []gdconf.ActivityReward{}
		for _, weapon := range []bool{true, false} {
			ids := armors
			if weapon {
				ids = weapons
			}
			for _, id := range ids {
				if id == 0 || seen[id] || p.equipmentReferenced(id, weapon) {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
				seen[id] = true
				var template, level, wearer uint32
				var locked bool
				if weapon {
					row := p.GetItemModel().GetItemWeaponInfo(id)
					if row == nil || row.ItemBaseInfo == nil || row.ItemId != row.WeaponId {
						return nil, nil, proto.StatusCode_StatusCode_BadReq
					}
					template, level, wearer, locked = row.WeaponId, row.Level, row.WearerId, row.IsLock
				} else {
					row := p.GetItemModel().GetItemArmorInfo(id)
					if row == nil || row.ItemBaseInfo == nil || row.ItemId != row.ArmorId {
						return nil, nil, proto.StatusCode_StatusCode_BadReq
					}
					template, level, wearer, locked = row.ArmorId, row.Level, row.WearerId, row.IsLock
				}
				if locked || wearer != 0 {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
				rows, valid := gdconf.EquipmentDisassembly(weapon, template, level)
				if !valid {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				for _, row := range rows {
					if row.Chance < 1 && rand.Float64() >= row.Chance {
						continue
					}
					count := row.Min
					if row.Max > row.Min {
						count += rand.Int64N(row.Max - row.Min + 1)
					}
					rewards = append(rewards, gdconf.ActivityReward{ItemID: row.Item, ItemNum: count})
				}
			}
		}
		return p.ActivityTransaction(nil, rewards, func(staged *Player) proto.StatusCode {
			for _, id := range weapons {
				delete(staged.GetItemModel().ItemWeaponMap, id)
			}
			if len(armors) != 0 {
				staged.RecordActivityEvent(148, 0, uint64(len(armors)))
			}
			for _, id := range armors {
				delete(staged.GetItemModel().ItemArmorMap, id)
			}
			if len(weapons) != 0 {
				staged.RecordActivityEvent(int32(proto.EAchieveCondition_EAchieveCondition_DisassembleWeaponNum), 0, uint64(len(weapons)))
			}
			return proto.StatusCode_StatusCode_Ok
		})
	})
}
