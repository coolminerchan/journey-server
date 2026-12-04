package model

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
)

// Prepare rewards before acquiring the inventory lock. A detached model stages
// equipment factories so a bad reward never changes the player's instance index.
func PrepareGameplayItems(rewards []gdconf.GameplayReward, random func(int64) int64) ([]LifeBalance, []EBagItemTag, error) {
	return prepareGameplayItems(rewards, random, 0)
}

func PrepareGameplayItemsWithEquipmentCap(rewards []gdconf.GameplayReward, random func(int64) int64, cap uint32) ([]LifeBalance, []EBagItemTag, error) {
	if cap == 0 {
		return nil, nil, errInvalidReward
	}
	return prepareGameplayItems(rewards, random, cap)
}

func prepareGameplayItems(rewards []gdconf.GameplayReward, random func(int64) int64, cap uint32) ([]LifeBalance, []EBagItemTag, error) {
	stacks := []LifeBalance{}
	gear := []EBagItemTag{}
	for _, r := range rewards {
		item := gdconf.GetItemConfigure(r.ItemID)
		if item == nil || r.Min < 1 || r.Max < r.Min || r.Max > 1000000 {
			return nil, nil, errInvalidReward
		}
		if item.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Weapon) {
			if allowed, reason := gdconf.WeaponRewardAllowed(r.ItemID); !allowed {
				return nil, nil, fmt.Errorf("weapon reward %d rejected: %s", r.ItemID, reason)
			}
		}
		n := r.Min
		if r.Max > n {
			n += random(r.Max - n + 1)
		}
		tag := proto.EBagItemTag(item.NewBagItemTag)
		switch tag {
		case proto.EBagItemTag_EBagItemTag_Weapon, proto.EBagItemTag_EBagItemTag_Armor, proto.EBagItemTag_EBagItemTag_Poster, proto.EBagItemTag_EBagItemTag_Fashion:
			if n > 100 {
				return nil, nil, errInvalidReward
			}
			staged := &Player{}
			for count := int64(0); count < n; count++ {
				var value *AddItemCtx
				if tag == proto.EBagItemTag_EBagItemTag_Weapon {
					var prepared *ItemWeaponInfo
					if cap > 0 {
						prepared = GenItemWeaponInfoAtCap(r.ItemID, cap)
					} else {
						prepared = GenItemWeaponInfo(r.ItemID, 1)
					}
					if prepared != nil {
						value = &AddItemCtx{EBagItemTag: prepared, Num: 1}
					}
				} else if tag == proto.EBagItemTag_EBagItemTag_Armor && cap > 0 {
					if prepared := GenItemArmorInfoAtCap(r.ItemID, cap); prepared != nil {
						value = &AddItemCtx{EBagItemTag: prepared, Num: 1}
					}
				} else {
					value = staged.AddAllTypeItem(r.ItemID, 1)
				}
				if value == nil || value.EBagItemTag == nil {
					return nil, nil, errInvalidReward
				}
				gear = append(gear, value.EBagItemTag)
			}
		default:
			if !gameplayStackTag(tag) {
				return nil, nil, fmt.Errorf("%w: item %d has unsupported reward tag %d", errInvalidReward, r.ItemID, tag)
			}
			stacks = append(stacks, LifeBalance{ID: r.ItemID, Count: n, Tag: tag})
		}
	}
	return stacks, gear, nil
}

// A persisted, unclaimed reward may have been staged by an earlier engine.
// Recheck that reward at its grant boundary without examining or editing gear
// already in the player's inventory (including captured minigame instances).
func ValidateGameplayRewardGear(gear []EBagItemTag) error {
	for _, item := range gear {
		weapon, ok := item.(*ItemWeaponInfo)
		if !ok {
			continue
		}
		if weapon == nil || weapon.ItemBaseInfo == nil || weapon.ItemId != weapon.WeaponId {
			return errInvalidReward
		}
		cfg := gdconf.GetWeaponAllInfo(weapon.WeaponId)
		if cfg == nil || cfg.WeaponInfo == nil || int32(weapon.WeaponSystemType) != cfg.WeaponInfo.NewWeaponSystemType || cfg.PropertyGroup[weapon.PropertyIndex] == nil {
			return fmt.Errorf("unclaimed weapon has inconsistent system/property metadata")
		}
		if allowed, reason := gdconf.WeaponRewardAllowed(weapon.WeaponId); !allowed {
			return fmt.Errorf("unclaimed weapon reward %d rejected: %s", weapon.WeaponId, reason)
		}
	}
	return nil
}

type invalidReward struct{}

func (invalidReward) Error() string { return "unknown or unsupported gameplay reward" }

var errInvalidReward error = invalidReward{}

func gameplayStackTag(tag proto.EBagItemTag) bool {
	switch tag {
	case proto.EBagItemTag_EBagItemTag_PetMmaterials:
		// Pet materials already use ItemBaseInfo and its typed BaseItem wire
		// representation. Gameplay rewards must use that same persistent stack.
		return true
	case 1, 4, 6, 8, 9, 10, 11, 12, 13, 14, 15, 16, 18, 19, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51:
		return true
	}
	return false
}

func cloneGameplayGear(value EBagItemTag, id uint32) (EBagItemTag, error) {
	if value == nil {
		return nil, errInvalidReward
	}
	raw, e := json.Marshal(value)
	if e != nil {
		return nil, e
	}
	switch value.(type) {
	case *ItemFashionInfo:
		v := &ItemFashionInfo{}
		if json.Unmarshal(raw, v) != nil || v.ItemBaseInfo == nil || v.ItemType != proto.EBagItemTag_EBagItemTag_Fashion {
			return nil, errInvalidReward
		}
		cfg := gdconf.GetFashionAllInfo(v.ItemId)
		if cfg == nil || cfg.FashionId != v.OutfitId {
			return nil, errInvalidReward
		}
		v.PackType = proto.PackType_PackType_Inventory
		return v, nil
	case *ItemWeaponInfo:
		v := &ItemWeaponInfo{}
		if json.Unmarshal(raw, v) != nil || v.ItemBaseInfo == nil || v.WeaponId == 0 || v.ItemId == 0 || v.ItemType != 2 {
			return nil, errInvalidReward
		}
		v.InstanceId = id
		v.WearerId = 0
		v.WearerIndex = 0
		v.PackType = proto.PackType_PackType_Inventory
		return v, nil
	case *ItemArmorInfo:
		v := &ItemArmorInfo{}
		if json.Unmarshal(raw, v) != nil || v.ItemBaseInfo == nil || v.ArmorId == 0 || v.ItemId == 0 || v.ItemType != 3 {
			return nil, errInvalidReward
		}
		v.InstanceId = id
		v.WearerId = 0
		v.WearerIndex = 0
		v.PackType = proto.PackType_PackType_Inventory
		return v, nil
	case *ItemPosterInfo:
		v := &ItemPosterInfo{}
		if json.Unmarshal(raw, v) != nil || v.ItemBaseInfo == nil || v.PosterId == 0 || v.ItemId == 0 || v.ItemType != 5 {
			return nil, errInvalidReward
		}
		v.InstanceId = id
		v.WearerId = 0
		v.PackType = proto.PackType_PackType_Inventory
		return v, nil
	}
	return nil, errInvalidReward
}
func (i *ItemModel) nextFreeGearIndex(after uint32) (uint32, bool) {
	for after < math.MaxUint32 {
		after++
		if i.ItemWeaponMap[after] == nil && i.ItemArmorMap[after] == nil && i.ItemPosterMap[after] == nil && i.ItemInscriptionMap[after] == nil && i.ItemPetInfoMap[after] == nil && i.TreasureMaps[after]==nil {
			return after, true
		}
	}
	return 0, false
}
func (i *ItemModel) stageGameplayGear(input []EBagItemTag) ([]EBagItemTag, uint32, error) {
	if len(input) > 1000 {
		return nil, 0, errInvalidReward
	}
	index := i.InstanceIndex
	out := []EBagItemTag{}
	for _, value := range input {
		if _, ok := value.(*ItemFashionInfo); ok {
			copy, e := cloneGameplayGear(value, 0)
			if e != nil {
				return nil, 0, e
			}
			out = append(out, copy)
			continue
		}
		var ok bool
		index, ok = i.nextFreeGearIndex(index)
		if !ok {
			return nil, 0, errInvalidReward
		}
		copy, e := cloneGameplayGear(value, index)
		if e != nil {
			return nil, 0, e
		}
		out = append(out, copy)
	}
	return out, index, nil
}
func (i *ItemModel) commitGameplayGear(values []EBagItemTag, index uint32) []*proto.ItemDetail {
	out := []*proto.ItemDetail{}
	for _, value := range values {
		switch v := value.(type) {
		case *ItemFashionInfo:
			if old := i.GetItemFashionMap()[v.OutfitId]; old != nil {
				value = old
			} else {
				i.GetItemFashionMap()[v.OutfitId] = v
			}
		case *ItemWeaponInfo:
			i.GetItemWeaponMap()[v.InstanceId] = v
		case *ItemArmorInfo:
			i.GetItemArmorMap()[v.InstanceId] = v
		case *ItemPosterInfo:
			i.GetItemPosterMap()[v.InstanceId] = v
		}
		out = append(out, value.ItemDetail())
	}
	if len(values) > 0 {
		i.InstanceIndex = index
	}
	return out
}
