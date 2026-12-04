package gdconf

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed WardrobeUnreleasedCatalog.json
var defaultWardrobeCatalog []byte

type WardrobeEntry struct {
	ID            uint32 `json:"id"`
	OnlyCharacter uint32 `json:"only_character"`
	Prefab        string `json:"prefab"`
	AssetPresent  bool   `json:"asset_present"`
	Sold          bool   `json:"sold"`
	Disabled      bool   `json:"disabled,omitempty"`
}
type WardrobeCatalog struct {
	Version  int `json:"version"`
	Channels map[string]struct {
		Version     string `json:"version"`
		ManifestSHA string `json:"manifest_sha256"`
	} `json:"channels"`
	Tables  map[string]string `json:"tables"`
	Entries []WardrobeEntry   `json:"entries"`
}

func ReadWardrobeCatalog(resource string) (*WardrobeCatalog, error) {
	var catalog WardrobeCatalog
	if err := json.Unmarshal(defaultWardrobeCatalog, &catalog); err != nil {
		return nil, err
	}
	for name, want := range catalog.Tables {
		data, err := os.ReadFile(filepath.Join(resource, "Excel", name))
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			return nil, fmt.Errorf("服饰目录与 %s 版本不一致", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(resource, "Config", "WardrobeUnreleasedCatalog.json"))
	if os.IsNotExist(err) {
		return &catalog, nil
	}
	if err != nil {
		return nil, err
	}
	var local WardrobeCatalog
	if err = json.Unmarshal(data, &local); err != nil {
		return nil, err
	}
	if local.Version != catalog.Version || len(local.Entries) != len(catalog.Entries) {
		return nil, fmt.Errorf("服饰目录版本或条数不一致")
	}
	for i, entry := range local.Entries {
		canonical := catalog.Entries[i]
		canonical.Disabled = entry.Disabled
		if canonical != entry {
			return nil, fmt.Errorf("服饰目录第 %d 项与当前版本不一致", i+1)
		}
		catalog.Entries[i] = canonical
	}
	return &catalog, nil
}
func GetWardrobeCatalog() *WardrobeCatalog {
	if cc == nil || cc.Excel == nil || cc.Excel.Fashion == nil {
		return nil
	}
	return cc.Excel.Fashion.Catalog
}
