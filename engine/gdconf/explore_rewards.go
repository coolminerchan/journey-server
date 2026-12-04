package gdconf

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
)

type ExploreRewardRange struct {
	ItemID uint32 `json:"item_id"`
	Min    int64  `json:"min"`
	Max    int64  `json:"max"`
}
type ExploreRewardTier struct {
	ID       uint32               `json:"id"`
	Duration int64                `json:"duration_seconds"`
	Pick     int                  `json:"pick"`
	Items    []ExploreRewardRange `json:"items"`
}
type ExploreRewardCatalog struct {
	Normal   map[uint32]ExploreRewardTier
	Interval map[uint32]ExploreRewardTier
}

// This quantity table is a user-authorized local rule. Explore.json itself
// contains candidates and timers, with no observed payout quantities. It
// supersedes the older ExtraGameplayPolicy explore_local_rule for normal
// expeditions and intervals; the once-only collection bonus is unchanged.
func LoadExploreRewards(resource string, explore *ExploreCatalog) (*ExploreRewardCatalog, error) {
	path := filepath.Join(resource, "Config", "ExploreRewardPolicy.json")
	if p := os.Getenv("JOURNEY_EXPLORE_REWARD_POLICY"); p != "" {
		path = p
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	if len(raw) > 256*1024 {
		return nil, fmt.Errorf("explore reward policy too large")
	}
	var policy struct {
		Version         int                 `json:"version"`
		Source          string              `json:"source"`
		ExploreSHA      string              `json:"explore_table_sha256"`
		ItemSHA         string              `json:"item_table_sha256"`
		Selection       string              `json:"selection"`
		CollectionBonus string              `json:"collection_bonus"`
		Normal          []ExploreRewardTier `json:"normal"`
		Interval        []ExploreRewardTier `json:"interval"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&policy); e != nil {
		return nil, e
	}
	if dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("trailing explore policy data")
	}
	if policy.Version != 1 || policy.Source != "user-authorized/local-tiered-rewards" || policy.Selection != "uniform_without_replacement" || policy.CollectionBonus != "retain_existing_once_each_candidate" || explore == nil {
		return nil, fmt.Errorf("explore reward policy header mismatch")
	}
	for name, want := range map[string]string{"Explore.json": policy.ExploreSHA, "Item.json": policy.ItemSHA} {
		table, err := os.ReadFile(filepath.Join(resource, "Excel", name))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(table)
		if len(want) != 64 || hex.EncodeToString(sum[:]) != want {
			return nil, fmt.Errorf("explore reward policy table mismatch: %s", name)
		}
	}
	itemRows, e := readActivityRows[struct{ ID uint32 }](filepath.Join(resource, "Excel"), "Item", "Item")
	if e != nil {
		return nil, e
	}
	valid := map[uint32]bool{}
	for _, r := range itemRows {
		valid[r.ID] = true
	}
	out := &ExploreRewardCatalog{Normal: map[uint32]ExploreRewardTier{}, Interval: map[uint32]ExploreRewardTier{}}
	for _, group := range []struct {
		rows   []ExploreRewardTier
		normal bool
	}{{policy.Normal, true}, {policy.Interval, false}} {
		for _, r := range group.rows {
			target := out.Interval
			duration := explore.Intervals[r.ID].Time
			if group.normal {
				target = out.Normal
				duration = explore.Areas[r.ID].NeedTime
			}
			if r.ID == 0 || duration <= 0 || r.Duration != duration || target[r.ID].ID != 0 || r.Pick < 1 || r.Pick > 3 || r.Pick > len(r.Items) || len(r.Items) > 32 {
				return nil, fmt.Errorf("invalid explore reward tier %d", r.ID)
			}
			ids := []uint32{}
			for _, v := range r.Items {
				if !valid[v.ItemID] || slices.Contains(ids, v.ItemID) || v.Min < 1 || v.Max < v.Min || v.Max > 1000000 {
					return nil, fmt.Errorf("invalid explore reward range %d/%d", r.ID, v.ItemID)
				}
				ids = append(ids, v.ItemID)
			}
			if group.normal {
				expected := []uint32{}
				for _, v := range explore.Areas[r.ID].ExploreAreaItem {
					if !slices.Contains(expected, v.RewarItemID) {
						expected = append(expected, v.RewarItemID)
					}
				}
				slices.Sort(ids)
				slices.Sort(expected)
				if !slices.Equal(ids, expected) {
					return nil, fmt.Errorf("explore candidate binding mismatch %d", r.ID)
				}
			}
			target[r.ID] = r
		}
	}
	if len(out.Normal) != len(explore.Areas) || len(out.Interval) != len(explore.Intervals) {
		return nil, fmt.Errorf("explore reward policy incomplete")
	}
	return out, nil
}

func GetExploreRewardCatalog() *ExploreRewardCatalog {
	if cc == nil || cc.PreservedWorld == nil {
		return nil
	}
	return cc.PreservedWorld.ExploreRewards
}
