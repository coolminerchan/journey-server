package gdconf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type CollectionGeometry struct {
	Version               uint32                    `json:"version"`
	ItemTableSHA256       string                    `json:"item_table_sha256"`
	CollectionTableSHA256 string                    `json:"collection_table_sha256"`
	Entries               []CollectionGeometryEntry `json:"entries"`
}
type CollectionGeometryEntry struct {
	SceneID        uint32 `json:"scene_id"`
	CollectionType uint32 `json:"collection_type"`
	PointID        uint32 `json:"point_id"`
}

// This file contains only observed scene/point membership, never player state.
// A missing file leaves these two categories unknown and cannot award progress.
func (g *GameConfig) loadCollectionGeometry() error {
	raw, e := os.ReadFile(filepath.Join(g.configPath, "CollectionGeometry.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if len(raw) == 0 || len(raw) > 2<<20 {
		return fmt.Errorf("collection geometry size")
	}
	var data CollectionGeometry
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if e = decoder.Decode(&data); e != nil {
		return e
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("collection geometry trailing data")
	}
	if data.Version != 1 || len(data.Entries) == 0 || len(data.Entries) > 10000 {
		return fmt.Errorf("collection geometry version or entries")
	}
	item, e := tableSHA256(filepath.Join(g.excelPath, "Item.json"))
	if e != nil {
		return e
	}
	collection, e := tableSHA256(filepath.Join(g.excelPath, "CollectionItem.json"))
	if e != nil {
		return e
	}
	if item != data.ItemTableSHA256 || collection != data.CollectionTableSHA256 {
		return fmt.Errorf("collection geometry table binding mismatch")
	}
	c := g.MapEvents
	seen := map[[3]uint32]bool{}
	scenes := map[uint32]bool{}
	c.GeometryPoints = map[uint32]map[uint32]bool{}
	for _, row := range data.Entries {
		kind, ok := map[uint32]int32{7: 4, 8: 3}[row.CollectionType]
		cfg := g.Excel.CollectionItem.ItemMap[row.PointID]
		if !ok || cfg == nil || cfg.NewCollectionType != int32(row.CollectionType) || c.CategoryLimits[row.SceneID][kind] == 0 {
			return fmt.Errorf("invalid collection geometry identity")
		}
		key := [3]uint32{row.SceneID, row.CollectionType, row.PointID}
		if seen[key] {
			return fmt.Errorf("duplicate collection geometry point")
		}
		seen[key] = true
		scenes[row.SceneID] = true
		if c.CategoryIDs[row.SceneID][kind] == nil {
			c.CategoryIDs[row.SceneID][kind] = map[uint32]bool{}
		}
		c.CategoryIDs[row.SceneID][kind][row.PointID] = true
		if c.GeometryPoints[row.PointID] == nil {
			c.GeometryPoints[row.PointID] = map[uint32]bool{}
		}
		c.GeometryPoints[row.PointID][row.SceneID] = true
	}
	for scene := range scenes {
		for _, kind := range []int32{3, 4} {
			if uint32(len(c.CategoryIDs[scene][kind])) != c.CategoryLimits[scene][kind] {
				return fmt.Errorf("incomplete geometry category scene=%d type=%d", scene, kind)
			}
		}
	}
	return nil
}

func CollectionLocation(scene, point uint32) (bool, bool) {
	c := GetMapEvents()
	if c == nil {
		return false, false
	}
	scenes, known := c.GeometryPoints[point]
	return known, scenes[scene]
}
