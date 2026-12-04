package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
)

// Called on an unpublished shared snapshot. One fixed, locked multiplayer tool
// is reused across rounds. Normal weapon presets and existing item stats stay
// untouched. The supported local default is the shipped 1019001 tool.
func (s *Player) EnsureMPWeapon(characterID uint32, playMode int32) (uint32, []*proto.ItemDetail, proto.StatusCode) {
	if playMode != 1 && playMode != 2 {
		return 0, nil, proto.StatusCode_StatusCode_BadReq
	}
	c := s.GetCharacterModel().GetCharacterInfo(characterID)
	if c == nil {
		return 0, nil, proto.StatusCode_StatusCode_BadReq
	}
	inventory := s.GetItemModel()
	valid := func(w *ItemWeaponInfo) bool {
		if w == nil || w.ItemBaseInfo == nil || w.ItemId != w.WeaponId || w.InstanceId == 0 || !gdconf.MPWeaponAllowed(w.WeaponId) || w.WeaponSystemType != 8 {
			return false
		}
		cfg := gdconf.GetWeaponAllInfo(w.WeaponId)
		p := cfg.PropertyGroup[w.PropertyIndex]
		return p != nil && w.Level >= uint32(p.MinLevel) && w.Level <= uint32(p.MaxLevel)
	}
	if w := inventory.GetItemWeaponInfo(c.MpGameWeapon); valid(w) {
		return w.InstanceId, nil, 1
	}
	ids := []uint32{}
	for id, w := range inventory.GetItemWeaponMap() {
		if valid(w) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if len(ids) > 0 {
		c.MpGameWeapon = ids[0]
		return ids[0], nil, 1
	}
	if !gdconf.MPWeaponAllowed(1019001) {
		return 0, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	w := genItemWeaponInfo(1019001, 1, 1)
	if w == nil {
		return 0, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	w.IsLock = true
	gear, index, e := inventory.stageGameplayGear([]EBagItemTag{w})
	if e != nil || len(gear) != 1 {
		return 0, nil, proto.StatusCode_StatusCode_SysErr
	}
	changed := inventory.commitGameplayGear(gear, index)
	c.MpGameWeapon = gear[0].(*ItemWeaponInfo).InstanceId
	return c.MpGameWeapon, changed, 1
}

func (s *Player) ClearMPWeapon(characterID uint32) {
	if s.Character == nil {
		return
	}
	for id, c := range s.Character.CharacterMap {
		if c != nil && (characterID == 0 || id == characterID) {
			c.MpGameWeapon = 0
		}
	}
}

// Other-player SceneCharacter carries a template ID. The personal Character
// and MPGameWeaponUpdateNotice carry an owned instance ID instead.
func (s *Player) MPSceneWeapon(c *CharacterInfo) uint32 {
	if c == nil || s.Item == nil {
		return 0
	}
	w := s.Item.ItemWeaponMap[c.MpGameWeapon]
	if w == nil || w.WeaponSystemType != 8 || (w.WeaponId != 1019001 && w.WeaponId != 1019011) {
		return 0
	}
	return w.WeaponId
}
