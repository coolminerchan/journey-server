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
