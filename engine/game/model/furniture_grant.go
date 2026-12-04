package model

import (
	"encoding/json"
	"fmt"

	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

type FurnitureGrantSummary struct {
	Total    int `json:"furniture_total"`
	Added    int `json:"furniture_added"`
	Owned    int `json:"furniture_owned"`
	Recorded int `json:"furniture_recorded"`
}

type FurnitureGrantPlan struct {
	FurnitureGrantSummary
	AddIDs  []uint32
	MarkIDs []uint32
}

func (s *Player) FurnitureGrantComplete(c *gdconf.FurnitureGrantCatalog) bool {
	if c == nil || len(c.GrantIDs) == 0 {
		return true
	}
	if s.Garden == nil || len(s.Garden.FurnitureGrantReceipts) < len(c.GrantIDs) {
		return false
	}
	for _, id := range c.GrantIDs {
		if !s.Garden.FurnitureGrantReceipts[id] {
			return false
		}
	}
	return true
}

// Plan uses raw private-home ownership, saved schemes and the placed-count ledger
// independently. A placement already in SQL must not create another copy.
func (s *Player) PlanFurnitureGrant(c *gdconf.FurnitureGrantCatalog, layout []byte) (*FurnitureGrantPlan, error) {
	if c == nil {
		return nil, fmt.Errorf("家具目录尚未载入")
	}
	var placed map[int64]*FurnitureDetailsInfo
	if len(layout) > 0 {
		if err := json.Unmarshal(layout, &placed); err != nil {
			return nil, err
		}
	}
	history := map[uint32]bool{}
	for _, row := range placed {
		if row != nil && row.FurnitureItemId > 0 {
			history[row.FurnitureItemId] = true
		}
	}
	if s.Garden != nil {
		for _, scheme := range s.Garden.SchemeMap {
			if scheme == nil {
				continue
			}
			for _, row := range scheme.FurnitureInfoMap {
				if row != nil && row.FurnitureItemId > 0 {
					history[row.FurnitureItemId] = true
				}
			}
		}
	}
	plan := &FurnitureGrantPlan{}
	plan.Total = len(c.GrantIDs)
	for _, id := range c.GrantIDs {
		stock, held := int64(0), int64(0)
		if s.Item != nil {
			if row := s.Item.ItemBaseInfo[id]; row != nil {
				if row.ItemId != id || row.ItemType != proto.EBagItemTag_EBagItemTag_Furniture || row.PackType != proto.PackType_PackType_Inventory || row.Num < 0 {
					return nil, fmt.Errorf("家具 %d 现有背包记录无效", id)
				}
				stock = row.Num
			}
			if row := s.Item.FurnitureItemMap[id]; row != nil {
				if row.Num < 0 || row.ItemId != id {
					return nil, fmt.Errorf("家具 %d 摆放记录无效", id)
				}
				held = row.Num
			}
		}
		issued := s.Garden != nil && s.Garden.FurnitureGrantReceipts[id]
		if !issued {
			plan.MarkIDs = append(plan.MarkIDs, id)
		}
		switch {
		case stock > 0:
			plan.Owned++
		case issued || held > 0 || history[id]:
			plan.Recorded++
		default:
			plan.AddIDs = append(plan.AddIDs, id)
		}
	}
	plan.Added = len(plan.AddIDs)
	return plan, nil
}

func (s *Player) EnsureFurnitureGrant(c *gdconf.FurnitureGrantCatalog) ([]*proto.ItemDetail, error) {
	if s.FurnitureGrantComplete(c) {
		return nil, nil
	}
	layout, err := db.ReadHomeLayoutForGrant(s.UserId)
	if err != nil {
		return nil, err
	}
	plan, err := s.PlanFurnitureGrant(c, layout)
	if err != nil {
		return nil, err
	}
	if len(plan.MarkIDs) == 0 {
		return nil, nil
	}
	_, changed, status := s.WorldRewardSnapshot(func(shadow *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		var changed []*proto.ItemDetail
		for _, id := range plan.AddIDs {
			if row := gdconf.GetItemConfigure(id); row == nil || row.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Furniture) || gdconf.GetHomeItemConfigure(id) == nil {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			row := shadow.GetItemModel().AddItemBase(id, 1)
			if row == nil {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
			changed = append(changed, row.ItemDetail())
		}
		garden := shadow.GetGardenModel()
		if garden.FurnitureGrantReceipts == nil {
			garden.FurnitureGrantReceipts = map[uint32]bool{}
		}
		for _, id := range plan.MarkIDs {
			garden.FurnitureGrantReceipts[id] = true
		}
		return nil, changed, proto.StatusCode_StatusCode_Ok
	})
	if status != proto.StatusCode_StatusCode_Ok {
		return nil, fmt.Errorf("家具补充未提交，状态 %d", status)
	}
	return changed, nil
}
