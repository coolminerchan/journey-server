package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

type MPMode struct {
	SubModeId, PlayerMin, PlayerMax, ItemUnlock uint32
	NewPlayMode                                 int32
	RoomCost                                    []int64
}
type MPGeometry struct {
	GameplayID    uint32   `json:"gameplay_id"`
	SubModeID     uint32   `json:"sub_mode_id"`
	PlayMode      int32    `json:"play_mode"`
	Duration      int64    `json:"duration_seconds"`
	Objects       []int32  `json:"object_ids"`
	Thresholds    []uint32 `json:"reward_thresholds"`
	IntendedCount uint32   `json:"intended_count"`
}
type MPRewards struct {
	ItemID               uint32 `json:"item_id"`
	Units, Daily, Weekly uint32
}
type MultiplayerCatalog struct {
	Modes    map[uint32]map[uint32]MPMode
	Geometry map[uint32]MPGeometry
	Rewards  MPRewards
}

// Geometry is derived from the selected shipped prefabs. The small reward
// limits are explicit local rules; they are not claimed as publisher rates.
func LoadMultiplayer(resource string) (*MultiplayerCatalog, error) {
	path := filepath.Join(resource, "Config", "ExtraGameplayPolicy.json")
	if p := os.Getenv("JOURNEY_EXTRA_GAMEPLAY_POLICY"); p != "" {
		path = p
	}
	body, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var v struct {
		Version     int          `json:"version"`
		Source      string       `json:"source"`
		TableSHA    string       `json:"team_table_sha256"`
		ManifestSHA string       `json:"manifest_sha256"`
		Entries     []MPGeometry `json:"entries"`
		Rewards     struct {
			ItemID uint32 `json:"item_id"`
			Units  uint32 `json:"units_per_star"`
			Daily  uint32 `json:"daily_cap"`
			Weekly uint32 `json:"weekly_cap"`
		} `json:"local_rewards"`
		Explore struct {
			Units       int    `json:"candidate_units"`
			Probability string `json:"candidate_probability"`
			Bonus       string `json:"collection_bonus"`
		} `json:"explore_local_rule"`
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if e = d.Decode(&v); e != nil {
		return nil, e
	}
	table, e := os.ReadFile(filepath.Join(resource, "Excel", "TeamGameplay.json"))
	if e != nil {
		return nil, e
	}
	sum := sha256.Sum256(table)
	if v.Version != 1 || v.Source != "client-asset-evidence/local-gameplay-rules" || v.TableSHA != hex.EncodeToString(sum[:]) || len(v.ManifestSHA) != 64 || v.Rewards.ItemID != 121 || v.Rewards.Units != 100 || v.Rewards.Daily != 900 || v.Rewards.Weekly != 6000 || v.Explore.Units != 1 || v.Explore.Probability != "uniform_one" || v.Explore.Bonus != "each_candidate_once" {
		return nil, fmt.Errorf("extra gameplay policy binding mismatch")
	}
	modes, e := readActivityRows[struct {
		ID        uint32
		ModeItems []MPMode
	}](filepath.Join(resource, "Excel"), "TeamGameplay", "Mode")
	if e != nil {
		return nil, e
	}
	sub, e := readActivityRows[struct {
		ID           uint32
		SubModeItems []struct{ Index uint32 }
	}](filepath.Join(resource, "Excel"), "TeamGameplay", "SubMode")
	if e != nil {
		return nil, e
	}
	valid := map[uint32]uint32{}
	for _, r := range sub {
		for _, s := range r.SubModeItems {
			valid[s.Index] = r.ID
		}
	}
	c := &MultiplayerCatalog{Modes: map[uint32]map[uint32]MPMode{}, Geometry: map[uint32]MPGeometry{}, Rewards: MPRewards{v.Rewards.ItemID, v.Rewards.Units, v.Rewards.Daily, v.Rewards.Weekly}}
	for _, r := range modes {
		c.Modes[r.ID] = map[uint32]MPMode{}
		for _, s := range r.ModeItems {
			if s.PlayerMin < 2 || s.PlayerMax > 16 || s.PlayerMax < s.PlayerMin || s.NewPlayMode < 1 || s.NewPlayMode > 2 || len(s.RoomCost) != 2 || s.RoomCost[0] != 117 || s.RoomCost[1] < 1 {
				return nil, fmt.Errorf("unsupported team mode")
			}
			c.Modes[r.ID][s.SubModeId] = s
		}
	}
	if len(v.Entries) != 20 {
		return nil, fmt.Errorf("incomplete gameplay geometry")
	}
	for _, r := range v.Entries {
		if r.GameplayID == 0 || valid[r.GameplayID] != r.SubModeID || r.Duration < 10 || r.Duration > 1800 || len(r.Objects) == 0 || len(r.Objects) > 4096 || len(r.Thresholds) != 3 || r.Thresholds[0] == 0 || r.Thresholds[0] > r.Thresholds[1] || r.Thresholds[1] > r.Thresholds[2] || c.Geometry[r.GameplayID].GameplayID != 0 {
			return nil, fmt.Errorf("invalid gameplay geometry")
		}
		matched := false
		for _, m := range c.Modes {
			if s, ok := m[r.SubModeID]; ok && s.NewPlayMode == r.PlayMode {
				matched = true
			}
		}
		if !matched {
			return nil, fmt.Errorf("unexposed gameplay mode")
		}
		seen := map[int32]bool{}
		for _, id := range r.Objects {
			if id < 0 || id > 4095 || seen[id] {
				return nil, fmt.Errorf("invalid gameplay object")
			}
			seen[id] = true
		}
		c.Geometry[r.GameplayID] = r
	}
	return c, nil
}
func GetMultiplayer() *MultiplayerCatalog {
	if cc == nil || cc.PreservedWorld == nil {
		return nil
	}
	return cc.PreservedWorld.Multiplayer
}

func MultiplayerGlobalsSupported() bool {
	expected := map[string][]string{"GameCoinBuy": {"102", "5", "1"}, "GameCoinMax": {"6"}, "GameCoinDayRecover": {"6"}, "GameCoinTimeRecover": {"10800"}, "TeamPlayReadyTimeout": {"10"}, "TeamPlayStartCountDown": {"3"}, "TeamGameMaxTime": {"1800"}, "TeamNameMaxLen": {"20"}, "TeamKickRejoinCD": {"15120"}}
	for key, want := range expected {
		row := GetGlobalConfigConfigure(key)
		if row == nil || !slices.Equal(row.Values, want) {
			return false
		}
	}
	return true
}
