package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Called only on the detached exchange snapshot. Its costs, node receipt and
// fixed Life inventory instance are published together after SQL commits.
func (s *Player) BlessingNodeTransaction(defID, nodeID uint32, costs map[uint32]int64, reward gdconf.ActivityReward, commit func(*Player) proto.StatusCode) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	item := gdconf.GetItemConfigure(reward.ItemID)
	weapon := gdconf.GetWeaponAllInfo(reward.ItemID)
	if item == nil || item.NewBagItemTag != 2 || weapon == nil || weapon.WeaponInfo == nil || weapon.WeaponInfo.NewWeaponSystemType != 6 {
		return s.ActivityTransaction(costs, []gdconf.ActivityReward{reward}, commit)
	}
	if reward.ItemNum != 1 || !gdconf.BlessingLifeWeaponAllowed(defID, nodeID, reward.ItemID) {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	return s.fixedLifeWeaponTransaction(reward.ItemID, costs, commit)
}

// The caller validates a fixed source and owns the detached transaction snapshot.
func (s *Player) fixedLifeWeaponTransaction(weaponID uint32, costs map[uint32]int64, commit func(*Player) proto.StatusCode) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	value := GenItemWeaponInfoAtCap(weaponID, min(uint32(100), max(uint32(1), s.shopLevel())))
	if value == nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	_, changed, code := s.ActivityTransaction(costs, nil, commit)
	if code != 1 {
		return nil, nil, code
	}
	prepared, index, err := s.GetItemModel().stageGameplayGear([]EBagItemTag{value})
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	items := s.GetItemModel().commitGameplayGear(prepared, index)
	return items, append(changed, items...), 1
}
