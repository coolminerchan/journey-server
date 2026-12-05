package model

import "gucooing/lolo/gdconf"

// This capability describes only the current connection's content table.
func (s *Player) SetFurnitureRetailResource(version string) {
	s.wardrobeRetailReady = false
	s.fashionRetailReady = false
	switch version {
	case "2026-12-05-23-00-41", "2026-10-21-14-05-50_2026-12-05-23-00-41", "2026-12-05-23-00-31", "2026-10-21-14-06-13_2026-12-05-23-00-31":
		s.wardrobeRetailReady = true
		fallthrough
	case "2026-12-05-12-00-41", "2026-10-21-14-05-50_2026-12-05-12-00-41", "2026-12-05-12-00-31", "2026-10-21-14-06-13_2026-12-05-12-00-31":
		s.fashionRetailReady = true
		fallthrough
	case "2026-12-02-20-00-41", "2026-10-21-14-05-50_2026-12-02-20-00-41",
		"2026-12-02-20-00-31", "2026-10-21-14-06-13_2026-12-02-20-00-31":
		s.furnitureRetailReady = true
	default:
		s.furnitureRetailReady = false
	}
}

func (s *Player) FurnitureRetailReady() bool { return s != nil && s.furnitureRetailReady }

func (s *Player) CanUseFurnitureRetailGrid(shop, grid uint32) bool {
	if id := gdconf.WardrobeRetailItem(shop, grid); id != 0 {
		if s == nil || !s.wardrobeRetailReady {
			return false
		}
		if gdconf.OriginalUnavailableOutfit(id) {
			catalog := gdconf.GetWardrobeCatalog()
			if catalog == nil {
				return false
			}
			for _, e := range catalog.Entries {
				if e.ID == id {
					return e.AssetPresent && !e.Disabled && (e.OnlyCharacter == 0 || s.Character != nil && s.Character.CharacterMap[e.OnlyCharacter] != nil)
				}
			}
			return false
		}
		return true
	}
	if gdconf.IsCommissionPassFashionGrid(shop, grid) {
		return s != nil && s.fashionRetailReady
	}
	return !gdconf.IsFurnitureRetailGrid(shop, grid) || s.FurnitureRetailReady()
}
