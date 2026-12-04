package gdconf

import (
	"fmt"
	"gucooing/lolo/protocol/proto"
)

type Exhibit struct{ ID, ItemID, CollectionID, SuccessRate uint32 }
type ArchaeologyGoal struct{ AchieveID, RewardID uint32 }
type ArchaeologyCatalog struct {
	Exhibits map[proto.EArchaeologyType][]Exhibit
	ItemIDs  map[uint32]bool
	Goals    map[proto.EArchaeologyType][]ArchaeologyGoal
	Shovels  map[uint32]uint32
}

func (g *GameConfig) loadArchaeology() error {
	c := &ArchaeologyCatalog{Exhibits: map[proto.EArchaeologyType][]Exhibit{}, ItemIDs: map[uint32]bool{}, Goals: map[proto.EArchaeologyType][]ArchaeologyGoal{}, Shovels: map[uint32]uint32{}}
	for kind, name := range []string{"Book", "Treasure", "Utensil", "Furniture", "Shovel"} {
		rows, err := readActivityRows[Exhibit](g.excelPath, name, name)
		if err != nil {
			return err
		}
		category := proto.EArchaeologyType(kind)
		for _, r := range rows {
			if r.CollectionID == 0 {
				continue
			}
			if r.ItemID == 0 {
				r.ItemID = r.ID
			}
			if r.ID == 0 || r.ItemID == 0 || g.Excel.Reward.Pools[r.CollectionID] == nil {
				return fmt.Errorf("invalid exhibit %s/%d", name, r.ID)
			}
			c.Exhibits[category] = append(c.Exhibits[category], r)
			c.ItemIDs[r.ItemID] = true
			if name == "Shovel" {
				c.Shovels[r.ItemID] = r.SuccessRate
			}
		}
	}
	rows, err := readActivityRows[struct {
		NewArchaeologyType proto.EArchaeologyType
		Items              []ArchaeologyGoal
	}](g.excelPath, "ArchaeologyAchieve", "ArchaeologyAchieve")
	if err != nil {
		return err
	}
	for _, row := range rows {
		c.Goals[row.NewArchaeologyType] = row.Items
	}
	g.Archaeology = c
	return nil
}
func GetArchaeology() *ArchaeologyCatalog {
	if cc == nil {
		return nil
	}
	return cc.Archaeology
}

type DigSite struct {
	Group, Point uint32
	X, Z, Size   float64
}

func (d DigSite) Contains(pos *proto.Vector3) bool {
	if pos == nil || d.Size <= 0 {
		return false
	}
	x, z := float64(pos.X)/100, float64(pos.Z)/100
	return x >= d.X-d.Size && x <= d.X+2*d.Size && z >= d.Z-d.Size && z <= d.Z+2*d.Size
}
