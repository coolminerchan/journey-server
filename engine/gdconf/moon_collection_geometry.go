package gdconf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Geometric membership only. No numeric ID prefixes, account history or dated
// task state are used to infer where a collectible physically exists.
type MoonCollectionGeometry struct {
	Version               uint32                     `json:"version"`
	ItemTableSHA256       string                     `json:"item_table_sha256"`
	CollectionTableSHA256 string                     `json:"collection_table_sha256"`
	Entries               []CollectionGeometryEntry  `json:"entries"`
	Locations             map[uint32]map[uint32]bool `json:"-"`
}

func (g *GameConfig) loadMoonCollectionGeometry() error {
	path := os.Getenv("JOURNEY_MOON_COLLECTION_GEOMETRY")
	if path == "" {
		path = filepath.Join(g.configPath, "MoonCollectionGeometry.json")
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > 2<<20 {
		return fmt.Errorf("moon geometry size")
	}
	data := &MoonCollectionGeometry{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(data); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("moon geometry trailing data")
	}
	if data.Version != 1 || len(data.Entries) == 0 || len(data.Entries) > 10000 {
		return fmt.Errorf("moon geometry version or entries")
	}
	item, err := tableSHA256(filepath.Join(g.excelPath, "Item.json"))
	if err != nil {
		return err
	}
	collection, err := tableSHA256(filepath.Join(g.excelPath, "CollectionItem.json"))
	if err != nil {
		return err
	}
	if data.ItemTableSHA256 != item || data.CollectionTableSHA256 != collection {
		return fmt.Errorf("moon geometry table binding")
	}
	data.Locations = map[uint32]map[uint32]bool{}
	for _, row := range data.Entries {
		cfg := g.Excel.CollectionItem.ItemMap[row.PointID]
		if row.CollectionType != 10 || cfg == nil || cfg.NewCollectionType != 10 || g.Config.SceneConfig.SceneMap[row.SceneID] == nil {
			return fmt.Errorf("moon geometry point or scene")
		}
		if data.Locations[row.PointID] == nil {
			data.Locations[row.PointID] = map[uint32]bool{}
		}
		if data.Locations[row.PointID][row.SceneID] {
			return fmt.Errorf("duplicate moon geometry entry")
		}
		data.Locations[row.PointID][row.SceneID] = true
	}
	// Keep the legacy 124x5 grant, bound to the existing fixed reward107.
	pool := g.Excel.Reward.Pools[107]
	if pool == nil || len(pool.RewardPoolGroup) != 1 {
		return fmt.Errorf("moon reward107 binding")
	}
	rows := g.Excel.Reward.PoolItems[uint32(pool.RewardPoolGroup[0].RewardPoolGroupID)]
	if rows == nil || len(rows.RewardItemPoolGroup) != 1 {
		return fmt.Errorf("moon reward107 rows")
	}
	r := rows.RewardItemPoolGroup[0]
	if r.ItemID != 124 || r.ItemMinCount != 5 || r.ItemMaxCount != 5 || len(r.NeedItems) != 0 {
		return fmt.Errorf("moon reward107 must preserve item124x5")
	}
	g.MoonCollections = data
	return nil
}

func MoonCollectionLocation(scene, point uint32) bool {
	return cc != nil && cc.MoonCollections != nil && cc.MoonCollections.Locations[point][scene]
}

func GetMoonCollectionGeometry() *MoonCollectionGeometry {
	if cc == nil {
		return nil
	}
	return cc.MoonCollections
}
