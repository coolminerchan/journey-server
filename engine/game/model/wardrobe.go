package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

type WardrobeDyes struct {
	Outfit  uint32                       `json:"outfit,omitempty"`
	Dye     uint32                       `json:"dye,omitempty"`
	Picture uint32                       `json:"picture,omitempty"`
	Misses  uint32                       `json:"misses,omitempty"`
	Pending *proto.UnSaveOutfitDyeScheme `json:"pending,omitempty"`
}

func (p *Player) OwnedDyeOutfit(id uint32) *ItemFashionInfo {
	c := gdconf.GetFashionAllInfo(id)
	if c == nil || c.FashionInfo == nil || c.FashionInfo.AssetFullName == "" {
		return nil
	}
	f := p.GetItemModel().GetItemFashionInfo(id)
	if f == nil || f.ItemBaseInfo == nil || f.OutfitId != id {
		return nil
	}
	return f
}

// A present, locked row is a slot earned by acquiring another copy. The
// wardrobe can activate it without currency. An absent row is a paid slot.
func (f *ItemFashionInfo) addSewnSlot(limit uint32) {
	if f.DyeSchemes == nil {
		f.DyeSchemes = make(map[uint32]*OutfitDyeScheme)
	}
	for slot := uint32(0); slot < limit; slot++ {
		if f.DyeSchemes[slot] == nil {
			f.DyeSchemes[slot] = &OutfitDyeScheme{SchemeIndex: slot, IsUnLock: slot == 0}
			return
		}
	}
}

// Only completed craft counts and personal draw records prove ownership.
// These are lower bounds. Existing dye colors and additional slots win.
func (p *Player) MissingWardrobeEvidence() map[uint32]uint32 {
	required := make(map[uint32]uint32)
	cfg := gdconf.GetLifeConfig(proto.LifeType_LifeType_Sewing)
	if cfg != nil && p.Craft != nil {
		limit := GiftGlobalLimit("Fashion_ColoringPlan_Count", 0)
		for recipe, count := range p.Craft.Counts[uint32(proto.LifeType_LifeType_Sewing)] {
			r := cfg.Recipes[recipe]
			if r != nil && count > 0 && gdconf.GetFashionAllInfo(r.GetItemID) != nil {
				required[r.GetItemID] = uint32(min(uint64(limit), uint64(required[r.GetItemID])+min(count, uint64(limit))))
			}
		}
	}
	catalog := gdconf.GetActivityCatalog()
	if catalog != nil && p.Activities != nil {
		for activity, period := range p.Activities.Periods {
			def := catalog.Instances[activity]
			if period == nil || def.NewActivityType != 6 || len(period.TurntableRecords) == 0 {
				continue
			}
			pool := catalog.TurntablePools[catalog.Turntables[def.Template()].TurntablePoolID]
			styles := make(map[uint32]gdconf.TurntableSlot)
			for _, slot := range pool.TurntablePoolItem {
				if gdconf.GetFashionAllInfo(slot.ItemID) != nil {
					styles[slot.Index] = slot
				}
			}
			for _, draw := range period.TurntableRecords {
				slot, ok := styles[draw.GetIndex()]
				if ok && draw.GetDrawTime() > 0 && draw.GetItemId() == slot.ItemID && draw.GetItemNum() > 0 && int64(draw.GetItemNum()) == slot.ItemNum {
					required[slot.ItemID] = max(required[slot.ItemID], 1)
				}
			}
		}
	}
	missing := make(map[uint32]uint32)
	for id, count := range required {
		var outfit *ItemFashionInfo
		if p.Item != nil {
			outfit = p.Item.ItemFashionMap[id]
		}
		if outfit != nil && (outfit.ItemBaseInfo == nil || outfit.ItemId != id || outfit.OutfitId != id) {
			continue
		}
		for slot := uint32(0); slot < count; slot++ {
			if outfit == nil || outfit.GetDyeScheme(slot) == nil {
				missing[id] = count
				break
			}
		}
	}
	return missing
}

func (p *Player) RestoreWardrobeEvidence(missing map[uint32]uint32) {
	wardrobe := p.GetItemModel().GetItemFashionMap()
	for id, count := range missing {
		f := wardrobe[id]
		if f == nil {
			f = NewWardrobeStock(id)
			wardrobe[id] = f
		}
		for slot := uint32(0); slot < count; slot++ {
			if f.GetDyeScheme(slot) == nil {
				f.addSewnSlot(count)
			}
		}
	}
}

func (s *OutfitDyeScheme) SetColor(c *proto.PosColor) {
	v := &PosColor{Pos: c.Pos, Red: c.Red, Green: c.Green, Blue: c.Blue}
	for i, old := range s.Colors {
		if old != nil && old.Pos == v.Pos {
			s.Colors[i] = v
			return
		}
	}
	s.Colors = append(s.Colors, v)
}
