package model

import "gucooing/lolo/gdconf"

// This capability describes only the current connection's content table.
func (s *Player) SetFurnitureRetailResource(version string) {
	switch version {
	case "2026-12-02-20-00-41", "2026-10-21-14-05-50_2026-12-02-20-00-41",
		"2026-12-02-20-00-31", "2026-10-21-14-06-13_2026-12-02-20-00-31":
		s.furnitureRetailReady = true
	default:
		s.furnitureRetailReady = false
	}
}

func (s *Player) FurnitureRetailReady() bool { return s != nil && s.furnitureRetailReady }

func (s *Player) CanUseFurnitureRetailGrid(shop, grid uint32) bool {
	return !gdconf.IsFurnitureRetailGrid(shop, grid) || s.FurnitureRetailReady()
}
