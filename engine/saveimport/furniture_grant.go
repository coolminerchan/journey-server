package saveimport

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"

	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

type furnitureQuery interface{ QueryRow(string, ...any) *sql.Row }

func bindOfflineFurniture(storage furnitureQuery, c *offlineContext, id uint32) error {
	policy, err := gdconf.ReadFurnitureGrantCatalog(c.Resource)
	if err != nil {
		return err
	}
	var layout []byte
	err = storage.QueryRow("SELECT garden_furniture_info_map FROM of_home WHERE user_id=? AND scene_id=9999", id).Scan(&layout)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	manifest, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	sum := sha256.New()
	sum.Write(c.Fingerprint)
	sum.Write(manifest)
	sum.Write(layout)
	c.Furniture, c.FurnitureLayout, c.Fingerprint = policy, layout, sum.Sum(nil)
	return nil
}

func planOfflineFurniture(raw []byte, top map[string]json.RawMessage, p *model.Player, c *offlineContext, report *OfflineOptionReport) (*OfflineOptionReport, []byte, error) {
	plan, err := p.PlanFurnitureGrant(c.Furniture, c.FurnitureLayout)
	if err != nil {
		return nil, nil, err
	}
	report.FurnitureGrantSummary = &plan.FurnitureGrantSummary
	if len(plan.MarkIDs) == 0 {
		report.NoChange = true
		return report, raw, nil
	}
	patchNested := func(section []byte, field string, changes map[string]json.RawMessage) ([]byte, error) {
		outer, e := optionObject(section)
		if e != nil {
			return nil, e
		}
		var fields map[string]json.RawMessage
		if e = json.Unmarshal(outer, &fields); e != nil {
			return nil, e
		}
		inner, e := optionObject(fields[field])
		if e != nil {
			return nil, e
		}
		updated, e := patchJSONModules(inner, changes)
		if e != nil {
			return nil, e
		}
		return patchJSONModules(outer, map[string]json.RawMessage{field: updated})
	}
	updates := map[string]json.RawMessage{}
	if len(plan.AddIDs) > 0 {
		newStock := map[string]json.RawMessage{}
		var itemFields map[string]json.RawMessage
		item, e := optionObject(top["item"])
		if e != nil {
			return nil, nil, e
		}
		if e = json.Unmarshal(item, &itemFields); e != nil {
			return nil, nil, e
		}
		base, e := optionObject(itemFields["itemBaseInfo"])
		if e != nil {
			return nil, nil, e
		}
		var stock map[string]json.RawMessage
		if e = json.Unmarshal(base, &stock); e != nil {
			return nil, nil, e
		}
		for _, id := range plan.AddIDs {
			key := strconv.FormatUint(uint64(id), 10)
			if existing := stock[key]; len(existing) > 0 && !bytes.Equal(bytes.TrimSpace(existing), []byte("null")) {
				row, e := patchJSONModules(existing, map[string]json.RawMessage{"num": []byte("1")})
				if e != nil {
					return nil, nil, e
				}
				newStock[key] = row
			} else {
				row, e := json.Marshal(model.ItemBaseInfo{ItemId: id, ItemType: proto.EBagItemTag_EBagItemTag_Furniture, PackType: proto.PackType_PackType_Inventory, Num: 1})
				if e != nil {
					return nil, nil, e
				}
				newStock[key] = row
			}
		}
		updates["item"], err = patchNested(item, "itemBaseInfo", newStock)
		if err != nil {
			return nil, nil, err
		}
	}
	marks := map[string]json.RawMessage{}
	for _, id := range plan.MarkIDs {
		marks[fmt.Sprint(id)] = []byte("true")
	}
	updates["garden"], err = patchNested(top["garden"], "furnitureGrantReceipts", marks)
	if err != nil {
		return nil, nil, err
	}
	after, err := patchJSONModules(raw, updates)
	if err != nil {
		return nil, nil, err
	}
	return report, after, nil
}
