package gdconf

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type ActivityChestRewardPolicy struct {
	Version    uint32           `json:"version"`
	Enabled    bool             `json:"enabled"`
	Source     string           `json:"source"`
	ActivityID uint32           `json:"activity_id"`
	DungeonID  uint32           `json:"dungeon_id"`
	BoxID      uint32           `json:"box_id"`
	CostItem   uint32           `json:"cost_item_id"`
	CostCount  uint32           `json:"cost_count"`
	Rewards    []GameplayReward `json:"rewards"`
}

func (g *GameConfig) loadActivityChestPolicy() error {
	raw, e := os.ReadFile(filepath.Join(g.configPath, "ActivityChestRewardPolicy.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var p ActivityChestRewardPolicy
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || p.Version != 1 || p.Source != "user-authorized/local" || p.ActivityID != 5089 || p.DungeonID != 9600109 || p.BoxID != 39600105 || p.CostItem != 6025 || p.CostCount != 1 || len(p.Rewards) != 3 {
		return errors.New("invalid local Hotpot chest policy")
	}
	// The narrowly authorized values are a local rule, not an invented official
	// box binding. Neither world overrides nor the original reward tables change.
	for i, want := range []GameplayReward{{102, 50, 50}, {101, 5000, 5000}, {6029, 2, 2}} {
		if p.Rewards[i] != want {
			return errors.New("local Hotpot chest reward differs from authorized rule")
		}
	}
	r := g.Excel.Dungeon.DungeonMap[p.DungeonID]
	box := g.Excel.TreasureBox.TreasureBoxMap[p.BoxID]
	if r == nil || r.NewConsumptionMode != 3 || r.ItemID != int32(p.CostItem) || r.ItemNum != int32(p.CostCount) || box == nil || box.NewTreasureBoxRewardType != r.NewTreasureBoxRewardType {
		return errors.New("local Hotpot chest configuration no longer matches")
	}
	s := g.Config.SceneConfig.DungeonSceneMap[p.DungeonID]
	count := 0
	if s != nil {
		for _, b := range s.Info.CollectionTreasureInfos {
			if uint32(b.ID) == p.BoxID {
				count++
			}
		}
	}
	if count != 1 {
		return errors.New("local Hotpot chest must identify exactly one actual dungeon box")
	}
	g.ActivityChestRewards = &p
	return nil
}
func GetActivityChestRewardPolicy() *ActivityChestRewardPolicy {
	if cc == nil {
		return nil
	}
	return cc.ActivityChestRewards
}
