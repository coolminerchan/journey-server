package saveimport

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/upgradematerials"
	"gucooing/lolo/protocol/proto"
)

func planUpgradeMaterials(raw []byte, top map[string]json.RawMessage, player *model.Player, ctx *offlineContext, r *OfflineOptionReport) (*OfflineOptionReport, []byte, error) {
	item, err := optionObject(top["item"])
	if err != nil {
		return nil, nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(item, &fields); err != nil {
		return nil, nil, err
	}
	base, err := optionObject(fields["itemBaseInfo"])
	if err != nil {
		return nil, nil, err
	}
	var existing map[string]json.RawMessage
	if err = json.Unmarshal(base, &existing); err != nil {
		return nil, nil, err
	}
	updates := map[string]json.RawMessage{}
	for _, mat := range upgradematerials.All {
		if ctx.CurrencyTypes[mat.ID] != mat.Tag {
			return nil, nil, fmt.Errorf("升级道具 %d 配置不符", mat.ID)
		}
		r.UpgradeTotal++
		key := fmt.Sprint(mat.ID)
		current := player.GetItemModel().GetItemBaseInfo(mat.ID)
		if current != nil {
			if current.ItemId != mat.ID || int32(current.ItemType) != mat.Tag || current.PackType != proto.PackType_PackType_Inventory || current.Num < 0 {
				return nil, nil, fmt.Errorf("升级道具 %d 库存无效", mat.ID)
			}
			if current.Num >= upgradematerials.StarterQuantity {
				continue
			}
			updates[key], err = patchJSONModules(existing[key], map[string]json.RawMessage{"num": json.RawMessage("9999")})
		} else {
			updates[key], err = json.Marshal(&model.ItemBaseInfo{ItemId: mat.ID, Num: upgradematerials.StarterQuantity, ItemType: proto.EBagItemTag(mat.Tag), PackType: proto.PackType_PackType_Inventory})
		}
		if err != nil {
			return nil, nil, err
		}
	}
	r.UpgradeAdded = len(updates)
	r.NoChange = len(updates) == 0
	if r.NoChange {
		return r, raw, nil
	}
	base, err = patchJSONModules(base, updates)
	if err != nil {
		return nil, nil, err
	}
	item, err = patchJSONModules(item, map[string]json.RawMessage{"itemBaseInfo": base})
	if err != nil {
		return nil, nil, err
	}
	out, err := patchJSONModules(raw, map[string]json.RawMessage{"item": item})
	return r, out, err
}
