package gdconf

import (
	"fmt"
	"gucooing/lolo/protocol/proto"
	"math"
)

// Scene classification comes from the actual configured scene table. Missing
// rows never inherit enum zero (MainCity) merely through a map's default value.
func (g *GameConfig) loadSceneTypes() error {
	rows, err := readActivityRows[struct {
		ID           uint32
		NewSceneType int32
		ProgressID   uint32
	}](g.excelPath, "Scene", "Scene")
	if err != nil {
		return err
	}
	g.SceneTypes = map[uint32]int32{}
	progress, err := readActivityRows[struct {
		ID                uint32
		SceneProgressInfo []struct{ Total int64 }
	}](g.excelPath, "Scene", "SceneProgress")
	if err != nil {
		return err
	}
	totals := map[uint32]uint32{}
	for _, row := range progress {
		var total uint64
		for _, part := range row.SceneProgressInfo {
			if part.Total < 0 || uint64(part.Total) > math.MaxUint32-total {
				return fmt.Errorf("invalid scene progress total %d", row.ID)
			}
			total += uint64(part.Total)
		}
		totals[row.ID] = uint32(total)
	}
	g.SceneProgressTotals = map[uint32]uint32{}
	for _, row := range rows {
		if row.ID != 0 {
			g.SceneTypes[row.ID] = row.NewSceneType
			if total := totals[row.ProgressID]; total > 0 {
				g.SceneProgressTotals[row.ID] = total
			}
		}
	}
	return nil
}

func SceneProgressTotal(id uint32) uint32 {
	if cc == nil {
		return 0
	}
	return cc.SceneProgressTotals[id]
}

func IsMainCityScene(id uint32) bool {
	if cc == nil {
		return false
	}
	kind, exists := cc.SceneTypes[id]
	return exists && kind == int32(proto.ESceneType_ESceneType_MainCity)
}
