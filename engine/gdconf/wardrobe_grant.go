package gdconf

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

//go:embed WardrobeUnreleasedCatalog.json
var defaultWardrobeCatalog []byte

// These styles have a verified prefab and only a hidden recipe that needs the
// finished style itself. The original acquisition tables provide no first copy.
// Keep unverified styles out of automatic grants, including past promotions.
var originalUnavailableOutfits = []uint32{
	4200552, 4200553, 4400042, 4400043, 4610071, 4610111, 4610141,
	4640011, 4640041, 4640061, 4640071, 4640081, 4640101, 4640111, 4640131,
}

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
	catalog, err := readWardrobeCatalog(resource)
	if err != nil {
		return nil, err
	}
	// The preserved catalog predates the commission/pass shelf in shop 18000.
	var styles []uint32
	if err = json.Unmarshal(commissionPassFashion, &styles); err != nil {
		return nil, err
	}
	listed := make(map[uint32]bool, len(styles))
	for _, id := range styles {
		listed[id] = true
	}
	for i := range catalog.Entries {
		entry := &catalog.Entries[i]
		if listed[entry.ID] {
			entry.Sold = true
		}
		if !slices.Contains(originalUnavailableOutfits, entry.ID) {
			entry.Disabled = true
		}
	}
	return catalog, nil
}

func readWardrobeCatalog(resource string) (*WardrobeCatalog, error) {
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

func OriginalUnavailableOutfit(id uint32) bool {
	return slices.Contains(originalUnavailableOutfits, id)
}
