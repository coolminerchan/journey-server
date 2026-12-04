package gdconf

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type StaticChestBinding struct {
	SceneID uint32 `json:"scene_id"`
	Index   uint32 `json:"index"`
	BoxID   uint32 `json:"box_id"`
	PoolID  uint32 `json:"pool_id"`
}
type StaticChestRewardPolicy struct {
	Version  uint32               `json:"version"`
	Enabled  bool                 `json:"enabled"`
	Source   string               `json:"source"`
	Note     string               `json:"note"`
	Bindings []StaticChestBinding `json:"bindings"`
}

func (g *GameConfig) loadStaticChestRewards() error {
	raw, e := os.ReadFile(filepath.Join(g.configPath, "StaticChestRewardPolicy.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var p StaticChestRewardPolicy
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || p.Version != 1 || p.Source != "user-authorized/local" || p.Note == "" || len(p.Bindings) > 10000 {
		return errors.New("invalid local Single chest policy")
	}
	seen := map[string]bool{}
	for _, b := range p.Bindings {
		key := fmt.Sprintf("%d:%d", b.SceneID, b.Index)
		if seen[key] || b.BoxID == 0 || b.PoolID == 0 {
			return errors.New("duplicate or invalid Single chest binding")
		}
		seen[key] = true
		s := g.Config.SceneConfig.SceneMap[b.SceneID]
		t := g.Excel.TreasureBox.TreasureBoxMap[b.BoxID]
		matched := false
		if s != nil {
			for _, row := range s.Info.CollectionTreasureInfos {
				if uint32(row.Index) == b.Index && uint32(row.ID) == b.BoxID {
					matched = true
				}
			}
		}
		if !matched || t == nil || t.NewTreasureBoxType != 1 || t.NewTreasureBoxRewardShowType != 3 {
			return errors.New("Single policy must reference an actual static scene instance")
		}
		pool := g.Excel.Reward.Pools[b.PoolID]
		if pool == nil || len(pool.RewardPoolGroup) != 1 {
			return errors.New("Single policy needs an existing fixed outer pool")
		}
		inner := g.Excel.Reward.PoolItems[uint32(pool.RewardPoolGroup[0].RewardPoolGroupID)]
		if inner == nil || len(inner.RewardItemPoolGroup) != 1 {
			return errors.New("Single policy needs an existing fixed item pool")
		}
		r := inner.RewardItemPoolGroup[0]
		if r.ItemID <= 0 || r.ItemMinCount <= 0 || r.ItemMinCount != r.ItemMaxCount || len(r.NeedItems) > 0 || r.ShowItemID != 0 {
			return errors.New("Single policy cannot invent weighted or conditional reward semantics")
		}
	}
	g.StaticChestRewards = &p
	return nil
}

func GetStaticChestRewardPolicy() *StaticChestRewardPolicy {
	if cc == nil {
		return nil
	}
	return cc.StaticChestRewards
}

func StaticChestRewardSpecs(scene, index, box, level uint32) ([]GameplayReward, error) {
	p := GetStaticChestRewardPolicy()
	if p == nil || !p.Enabled {
		return nil, errors.New("Single chest has no enabled explicit local reward binding")
	}
	for _, b := range p.Bindings {
		if b.SceneID == scene && b.Index == index && b.BoxID == box {
			pool := GetRewardPool(b.PoolID)
			if pool == nil || len(pool.RewardPoolGroup) != 1 {
				break
			}
			inner := GetRewardItemPool(uint32(pool.RewardPoolGroup[0].RewardPoolGroupID))
			if inner == nil || len(inner.RewardItemPoolGroup) != 1 {
				break
			}
			r := inner.RewardItemPoolGroup[0]
			if r.ItemID <= 0 || r.ItemMinCount <= 0 || r.ItemMinCount != r.ItemMaxCount || len(r.NeedItems) > 0 || r.ShowItemID != 0 || int32(level) < r.MinLevelLimit || r.MaxLevelLimit > 0 && int32(level) > r.MaxLevelLimit {
				break
			}
			return []GameplayReward{{ItemID: uint32(r.ItemID), Min: int64(r.ItemMinCount), Max: int64(r.ItemMaxCount)}}, nil
		}
	}
	return nil, errors.New("Single chest binding is absent, invalid or outside its configured level")
}
