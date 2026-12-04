package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"maps"
	"slices"
)

type wearable struct {
	detail       model.EBagItemTag
	owner, index *uint32
	condition    int32
}

func presetItems(p *model.Player, actor uint32, preset *model.EquipmentPreset) (map[uint32]wearable, bool) {
	cfg := gdconf.GetCharacterAll(actor)
	if cfg == nil || cfg.CharacterInfo == nil || preset == nil {
		return nil, false
	}
	system := cfg.CharacterInfo.NewWeaponSystemType
	items := map[uint32]wearable{}
	bag := p.GetItemModel()
	if id := preset.WeaponInstanceId; id != 0 {
		w := bag.GetItemWeaponInfo(id)
		if w == nil || w.ItemBaseInfo == nil {
			return nil, false
		}
		template := gdconf.GetWeaponAllInfo(w.WeaponId)
		if template == nil || template.WeaponInfo == nil || template.WeaponInfo.NewWeaponSystemType != system {
			return nil, false
		}
		items[id] = wearable{w, &w.WearerId, &w.WearerIndex, 145}
	}
	for slot, v := range preset.Armors {
		if v == nil || v.InstanceId == 0 {
			continue
		}
		id := v.InstanceId
		a := bag.GetItemArmorInfo(id)
		if a == nil || a.ItemBaseInfo == nil || items[id].detail != nil {
			return nil, false
		}
		rule := gdconf.GetArmorAllInfo(a.ArmorId)
		if rule == nil || rule.ArmorInfo == nil || rule.ArmorInfo.NewWeaponSystemType != system || int32(slot) != rule.ArmorInfo.NewEquipType {
			return nil, false
		}
		items[id] = wearable{a, &a.WearerId, &a.WearerIndex, 122}
	}
	for slot, v := range preset.Posters {
		if v == nil || v.InstanceId == 0 {
			continue
		}
		id := v.InstanceId
		poster := bag.GetItemPosterInfo(id)
		if slot < 0 || slot > 2 || poster == nil || poster.ItemBaseInfo == nil || gdconf.GetPosterAllInfo(poster.PosterId) == nil || items[id].detail != nil {
			return nil, false
		}
		items[id] = wearable{poster, &poster.WearerId, &poster.WearerIndex, 155}
	}
	return items, true
}

func patchPreset(preset *model.EquipmentPreset, input *proto.EquipmentPreset) bool {
	armorSlots := map[proto.EEquipType]bool{}
	for _, a := range input.Armors {
		if a == nil || a.EquipType < 0 || a.EquipType > 3 || armorSlots[a.EquipType] {
			return false
		}
		armorSlots[a.EquipType] = true
		preset.GetArmor(a.EquipType).InstanceId = a.ArmorId
	}
	posterSlots := map[proto.PosterIndex]bool{}
	for _, v := range input.Posters {
		if v == nil || v.PosterIndex < 0 || v.PosterIndex > 2 || posterSlots[v.PosterIndex] {
			return false
		}
		posterSlots[v.PosterIndex] = true
		preset.GetPoster(v.PosterIndex).InstanceId = v.PosterId
	}
	preset.WeaponInstanceId = input.Weapon
	return true
}

func clearTransferredEquipment(v *model.EquipmentPreset, ids map[uint32]bool) {
	if v == nil {
		return
	}
	if ids[v.WeaponInstanceId] {
		v.WeaponInstanceId = 0
	}
	for _, a := range v.Armors {
		if a != nil && ids[a.InstanceId] {
			a.InstanceId = 0
		}
	}
	for _, m := range v.Posters {
		if m != nil && ids[m.InstanceId] {
			m.InstanceId = 0
		}
	}
}

func (g *Game) saveEquipmentPreset(s *model.Player, actor, index uint32, change *proto.EquipmentPreset) ([]*proto.Character, []*proto.ItemDetail, proto.StatusCode) {
	return g.commitEquipmentPreset(s, actor, index, change, 0)
}

func (g *Game) commitEquipmentPreset(s *model.Player, actor, index uint32, change *proto.EquipmentPreset, tempSlot uint32) ([]*proto.Character, []*proto.ItemDetail, proto.StatusCode) {
	if actor == 0 || index >= gdconf.GetConstant().EquipmentPresetNum {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	affected := map[uint32]bool{actor: true}
	active := false
	items, _, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		chars := p.GetCharacterModel()
		char := chars.GetCharacterInfo(actor)
		if char == nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		old := char.GetEquipmentPreset(char.InUseEquipmentPresetIndex)
		previous, ok := presetItems(p, actor, old)
		if !ok {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		next := char.GetEquipmentPreset(index)
		if next == nil || (change != nil && !patchPreset(next, change)) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if tempSlot != 0 {
			if index != char.InUseEquipmentPresetIndex {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			item, code := p.DepositTemporaryEquipment(tempSlot)
			if code != 1 {
				return nil, nil, code
			}
			switch {
			case item.GetWeapon() != nil:
				next.WeaponInstanceId = item.GetWeapon().GetInstanceId()
			case item.GetArmor() != nil:
				cfg := gdconf.GetArmorAllInfo(item.GetArmor().GetArmorId())
				if cfg == nil || cfg.ArmorInfo == nil {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				next.GetArmor(proto.EEquipType(cfg.ArmorInfo.NewEquipType)).InstanceId = item.GetArmor().GetInstanceId()
			default:
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
		}

		desired, ok := presetItems(p, actor, next)
		if !ok {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if change != nil && char.InUseEquipmentPresetIndex != index {
			return nil, nil, 1
		}
		active = true
		char.InUseEquipmentPresetIndex = index
		transfer := map[uint32]map[uint32]bool{}
		events := map[int32]bool{}
		changed := map[uint32]*proto.ItemDetail{}
		for id, item := range desired {
			if *item.owner != actor {
				events[item.condition] = true
				if owner := *item.owner; owner != 0 {
					if chars.CharacterMap[owner] == nil {
						return nil, nil, proto.StatusCode_StatusCode_BadReq
					}
					if transfer[owner] == nil {
						transfer[owner] = map[uint32]bool{}
					}
					transfer[owner][id] = true
				}
			}
			*item.owner = actor
			*item.index = index
			changed[id] = item.detail.ItemDetail()
		}
		for id, other := range chars.CharacterMap {
			if other == nil || id == actor {
				continue
			}
			// Older saves could have an active assignment without a matching wearer.
			current := other.EquipmentPresetList[other.InUseEquipmentPresetIndex]
			if current != nil {
				check := func(k uint32) {
					if desired[k].detail != nil {
						if transfer[id] == nil {
							transfer[id] = map[uint32]bool{}
						}
						transfer[id][k] = true
					}
				}
				check(current.WeaponInstanceId)
				for _, v := range current.Armors {
					if v != nil {
						check(v.InstanceId)
					}
				}
				for _, v := range current.Posters {
					if v != nil {
						check(v.InstanceId)
					}
				}
			}
			if len(transfer[id]) != 0 {
				for _, v := range other.EquipmentPresetList {
					clearTransferredEquipment(v, transfer[id])
				}
				affected[id] = true
			}
		}
		for id, item := range previous {
			if desired[id].detail == nil && *item.owner == actor {
				*item.owner = 0
				*item.index = 0
				changed[id] = item.detail.ItemDetail()
			}
		}
		for kind := range events {
			p.RecordActivityEvent(kind, actor, 1)
		}
		out := []*proto.ItemDetail{}
		for _, id := range slices.Sorted(maps.Keys(changed)) {
			out = append(out, changed[id])
		}
		return out, nil, 1
	})
	if status != 1 {
		return nil, nil, status
	}
	ids := slices.Sorted(maps.Keys(affected))
	out := make([]*proto.Character, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.GetCharacterModel().GetCharacterInfo(id).Character())
	}
	if active {
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateEquip, ids...)
	}
	return out, items, 1
}

func (g *Game) CharacterEquipUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterEquipUpdateReq)
	rsp := &proto.CharacterEquipUpdateRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	if req.EquipmentPreset == nil {
		return
	}
	rsp.Character, rsp.Items, rsp.Status = g.saveEquipmentPreset(s, req.CharId, req.EquipmentPreset.PresetIndex, req.EquipmentPreset)
}
func (g *Game) CharacterEquipPresetSwitch(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterEquipPresetSwitchReq)
	rsp := &proto.CharacterEquipPresetSwitchRsp{Status: proto.StatusCode_StatusCode_BadReq, PresetIndex: req.PresetIndex}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	_, rsp.Items, rsp.Status = g.saveEquipmentPreset(s, req.CharId, req.PresetIndex, nil)
	g.mpActionReply(s, msg, rsp)
}
