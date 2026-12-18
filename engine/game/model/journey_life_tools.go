package model

import (
	"sort"

	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Read only the values used by the HUD, without normalizing an inventory,
// generating item instances, spending a cast or refreshing a timer.
func (p *Player) JourneyLifeStatus() map[string]any {
	out := map[string]any{}
	if p == nil || p.Item == nil {
		return out
	}
	count := func(id uint32) int64 {
		if x := p.Item.ItemBaseInfo[id]; x != nil {
			return x.Num
		}
		return 0
	}
	out["coins"], out["stamina"], out["energy"] = count(101), count(10), count(11)
	var bait int64
	for id := range gdconf.GetGameplayRules().Fishing.BaitLevels {
		bait += count(id)
	}
	out["bait"] = bait
	if x := p.Fishing; x != nil {
		out["casts"], out["pending"], out["species"] = x.Casts, x.Pending != nil, len(x.Fish)
	}
	var tools [][4]uint32
	for id, item := range p.Item.ItemWeaponMap {
		if item == nil || item.ItemBaseInfo == nil || id == 0 || item.InstanceId != id ||
			item.ItemId != item.WeaponId || item.WeaponSystemType != 6 || item.PackType != proto.PackType_PackType_Inventory {
			continue
		}
		row := gdconf.GetWeaponAllInfo(item.WeaponId)
		if row == nil || row.WeaponInfo == nil || row.WeaponInfo.NewWeaponSystemType != 6 {
			continue
		}
		w := row.WeaponInfo
		tools = append(tools, [4]uint32{uint32(w.NewWeaponType), id, item.Durability, uint32(max(0, w.Durability))})
	}
	sort.Slice(tools, func(i, j int) bool {
		if tools[i][0] != tools[j][0] {
			return tools[i][0] < tools[j][0]
		}
		return tools[i][1] < tools[j][1]
	})
	out["total"] = len(tools)
	out["tools"] = tools[:min(len(tools), 64)]
	return out
}

// Switching to a battle team while a life tool is held creates two competing
// equip transitions in the mobile presentation. Clear the transient held item
// before the first dungeon scene packet, preserving all owned tool references.
func (p *Player) JourneyStowTools(ids ...uint32) []*proto.ItemDetail {
	if p == nil || p.Character == nil {
		return nil
	}
	var updates []*proto.ItemDetail
	for _, id := range ids {
		c := p.Character.CharacterMap[id]
		if id == 0 || c == nil || c.ItemBaseInfo == nil || c.GatherWeapon == 0 {
			continue
		}
		c.GatherWeapon = 0
		updates = append(updates, c.ItemDetail())
	}
	if len(updates) != 0 {
		p.SetActiveTime()
	}
	return updates
}

// The Android interaction bar looks up the selected instance in the explorer's
// appearance. Do not change the held weapon, outfit or an existing selection.
// Only the player's own permanent inventory can populate empty tool slots.
func (p *Player) SelectOwnedLifeTools() []*proto.ItemDetail {
	if p == nil || p.Character == nil || p.Item == nil {
		return nil
	}
	tools := make(map[int32]uint32)
	for id, item := range p.Item.ItemWeaponMap {
		if id == 0 || item == nil || item.ItemBaseInfo == nil || item.InstanceId != id ||
			item.ItemId != item.WeaponId || item.WeaponSystemType != 6 ||
			item.PackType != proto.PackType_PackType_Inventory {
			continue
		}
		row := gdconf.GetWeaponAllInfo(item.WeaponId)
		if row == nil || row.WeaponInfo == nil || row.WeaponInfo.NewWeaponSystemType != 6 {
			continue
		}
		kind := row.WeaponInfo.NewWeaponType
		if (kind == 18 || kind == 22) && item.Durability == 0 {
			continue
		}
		if old := tools[kind]; old == 0 || id < old {
			tools[kind] = id
		}
	}
	if len(tools) == 0 {
		return nil
	}
	var ids []uint32
	for id, char := range p.Character.CharacterMap {
		if char == nil || char.CharacterAppearance == nil || char.ItemBaseInfo == nil {
			continue
		}
		a := char.CharacterAppearance
		changed := false
		set := func(key int32, slot *uint32) {
			if *slot == 0 && tools[key] != 0 {
				*slot = tools[key]
				changed = true
			}
		}
		set(4, &a.CollectionGlovesInstanceId)
		set(5, &a.LoggingAxeInstanceId)
		set(6, &a.MiningHammerInstanceId)
		set(7, &a.InsectNetInstanceId)
		set(8, &a.WaterBottleInstanceId)
		set(18, &a.FishingRodInstanceId)
		set(22, &a.ShovelInstanceId)
		if changed {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var out []*proto.ItemDetail
	for _, id := range ids {
		out = append(out, p.Character.CharacterMap[id].ItemDetail())
	}
	return out
}
