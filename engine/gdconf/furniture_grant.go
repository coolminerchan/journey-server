package gdconf

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed furniture_grant_catalog.json
var furnitureGrantManifest []byte

type FurnitureGrantCatalog struct {
	Version        uint32   `json:"version"`
	AutoGrant      bool     `json:"auto_grant"`
	ItemSHA        string   `json:"item_sha256"`
	HomeSHA        string   `json:"home_item_sha256"`
	GrantIDs       []uint32 `json:"grant_ids"`
	RetailReserved []uint32 `json:"retail_reserved_ids"`
}

func ReadFurnitureGrantCatalog(resource string) (*FurnitureGrantCatalog, error) {
	var c FurnitureGrantCatalog
	if err := json.Unmarshal(furnitureGrantManifest, &c); err != nil || c.Version != 1 {
		return nil, fmt.Errorf("家具目录格式无效")
	}
	for table, want := range map[string]string{"Item.json": c.ItemSHA, "HomeItem.json": c.HomeSHA} {
		b, err := os.ReadFile(filepath.Join(resource, "Excel", table))
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(b)
		if hex.EncodeToString(hash[:]) != want {
			return nil, fmt.Errorf("家具目录与 %s 的版本不一致", table)
		}
	}
	seen := map[uint32]bool{}
	for _, ids := range [][]uint32{c.GrantIDs, c.RetailReserved} {
		previous := uint32(0)
		for _, id := range ids {
			if id <= previous || seen[id] {
				return nil, fmt.Errorf("家具目录包含重复或无效的物品编号 %d", id)
			}
			seen[id], previous = true, id
		}
	}
	return &c, nil
}

func GetFurnitureGrantCatalog() *FurnitureGrantCatalog {
	if cc == nil || cc.Excel == nil || cc.Excel.HomeItem == nil {
		return nil
	}
	return cc.Excel.HomeItem.FurnitureGrant
}
