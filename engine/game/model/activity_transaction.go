package model

import (
	"encoding/json"
	"math"
	"reflect"

	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// ActivityTransaction stages all persistent modules, including cosmetics,
// characters and ability unlocks. No callback may send network messages.
func (s *Player) ActivityTransaction(costs map[uint32]int64, rewards []gdconf.ActivityReward, commit func(*Player) proto.StatusCode) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if len(rewards) > 1000 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	shadow := &Player{UserId: s.UserId, NickName: s.NickName, Created: s.Created}
	if err = json.Unmarshal(raw, shadow); err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	changed := []EBagItemTag{}
	for id, n := range costs {
		item := shadow.GetItemModel().GetItemBaseInfo(id)
		if id == 0 || n <= 0 || item == nil || item.Num < n {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		item.Num -= n
		changed = append(changed, item)
	}
	granted := []*proto.ItemDetail{}
	for _, reward := range rewards {
		cfg := gdconf.GetItemConfigure(reward.ItemID)
		if cfg != nil && proto.EBagItemTag(cfg.NewBagItemTag) == proto.EBagItemTag_EBagItemTag_Weapon {
			if ok, _ := gdconf.WeaponRewardAllowed(reward.ItemID); !ok {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
		}
		if cfg == nil || reward.ItemNum < 1 || reward.ItemNum > 1000000 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		count, quantity := int64(1), reward.ItemNum
		switch proto.EBagItemTag(cfg.NewBagItemTag) {
		case proto.EBagItemTag_EBagItemTag_Weapon, proto.EBagItemTag_EBagItemTag_Armor, proto.EBagItemTag_EBagItemTag_Poster, proto.EBagItemTag_EBagItemTag_Pet, proto.EBagItemTag_EBagItemTag_Inscription:
			if quantity > 1000 {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			count, quantity = quantity, 1
		}
		for n := int64(0); n < count; n++ {
			if previous := shadow.GetItemModel().GetItemBaseInfo(reward.ItemID); previous != nil && (previous.Num < 0 || previous.Num > math.MaxInt64-quantity) {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
			value := shadow.AddAllTypeItem(reward.ItemID, quantity)
			if value == nil || value.EBagItemTag == nil {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			granted = append(granted, value.AddItemDetail())
			changed = append(changed, value.EBagItemTag)
		}
	}
	if commit != nil {
		if status := commit(shadow); status != proto.StatusCode_StatusCode_Ok {
			return nil, nil, status
		}
	}
	// Only JSON-persisted fields are replaced. Connection, in-flight tasks,
	// save ownership and the player's live runtime identity remain untouched.
	publishActivityPlayer(s, shadow)
	s.RecordActivityCosts(costs)
	for _, reward := range rewards {
		s.RecordActivityEvent(2, reward.ItemID, uint64(reward.ItemNum))
	}
	notice := make([]*proto.ItemDetail, 0, len(changed))
	for _, item := range changed {
		notice = append(notice, item.ItemDetail())
	}
	return granted, notice, proto.StatusCode_StatusCode_Ok
}

func publishActivityPlayer(s, shadow *Player) {
	// ActivityDirty is runtime state. Publish it only after a successful commit.
	s.ActivityDirty = s.ActivityDirty || shadow.ActivityDirty
	if s.NebulaDirty == nil {
		s.NebulaDirty = map[uint32]bool{}
	}
	for id := range shadow.NebulaDirty {
		s.NebulaDirty[id] = true
	}
	if s.AchievementDirty == nil {
		s.AchievementDirty = map[uint32]bool{}
	}
	for id := range shadow.AchievementDirty {
		s.AchievementDirty[id] = true
	}
	dst, src := reflect.ValueOf(s).Elem(), reflect.ValueOf(shadow).Elem()
	kind := dst.Type()
	for i := 0; i < dst.NumField(); i++ {
		if kind.Field(i).PkgPath == "" && kind.Field(i).Tag.Get("json") != "-" {
			dst.Field(i).Set(src.Field(i))
		}
	}
}
