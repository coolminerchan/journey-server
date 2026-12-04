package gdconf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gucooing/lolo/protocol/excel"
	"math"
	"os"
	"path/filepath"
)

// These are explicitly local rules for server-only tables not present in the
// preserved client. Known item/level/size/reward definitions still come from Excel.
type GameplayReward struct {
	ItemID uint32 `json:"item_id"`
	Min    int64  `json:"min"`
	Max    int64  `json:"max"`
}
type FishingRules struct {
	CancelKeepsBait bool               `json:"cancel_keeps_bait"`
	Seconds         uint32             `json:"seconds"`
	Success         float64            `json:"success"`
	BaitLevels      map[uint32]uint32  `json:"bait_levels"`
	FishWeights     map[uint32]float64 `json:"fish_weights,omitempty"`
}
type DungeonRule struct {
	Rewards    []GameplayReward            `json:"rewards"`
	Free       bool                        `json:"free,omitempty"`
	BoxRewards map[uint32][]GameplayReward `json:"box_rewards,omitempty"`
}
type GameplayRules struct {
	InviteRecallEnabled     bool                   `json:"invite_recall_enabled,omitempty"`
	KoiEnabled              bool                   `json:"koi_activity_enabled,omitempty"`
	RedemptionCodesEnabled  bool                   `json:"redemption_codes_enabled,omitempty"`
	WardrobeClaimEnabled    bool                   `json:"wardrobe_unreleased_claim_enabled,omitempty"`
	PhotoShareEnabled       bool                   `json:"photo_share_enabled"`
	GomokuOnlineEnabled     bool                   `json:"gomoku_online_enabled,omitempty"`
	VirtualMonthCardEnabled bool                   `json:"virtual_month_card_enabled,omitempty"`
	IntervalAssistMode      string                 `json:"interval_assist_mode,omitempty"`
	Version                 uint32                 `json:"version"`
	Fishing                 FishingRules           `json:"fishing"`
	MinimumDungeonSeconds   uint32                 `json:"minimum_dungeon_seconds"`
	RepeatRewards           []GameplayReward       `json:"repeat_rewards"`
	Dungeons                map[uint32]DungeonRule `json:"dungeons,omitempty"`
	WeaponRewardPolicy      WeaponRewardPolicy     `json:"weapon_reward_policy"`
}

func DefaultGameplayRules() *GameplayRules {
	return &GameplayRules{Version: 1, PhotoShareEnabled: true, Fishing: FishingRules{CancelKeepsBait: true, Seconds: 10, Success: .8, BaitLevels: map[uint32]uint32{5021001: 1, 5021002: 3, 5021003: 5, 5021004: 7, 5021005: 7}}, MinimumDungeonSeconds: 1, RepeatRewards: []GameplayReward{{101, 300, 500}, {190, 2, 3}}, Dungeons: map[uint32]DungeonRule{}, WeaponRewardPolicy: WeaponRewardPolicy{Enabled: true}}
}
func (r *GameplayRules) Validate() error {
	if r.IntervalAssistMode != "" && r.IntervalAssistMode != "percent" && r.IntervalAssistMode != "fixed_minutes" {
		return fmt.Errorf("invalid interval assist mode")
	}
	if r.Version != 1 || r.Fishing.Seconds < 1 || r.Fishing.Seconds > 600 || math.IsNaN(r.Fishing.Success) || math.IsInf(r.Fishing.Success, 0) || r.Fishing.Success < 0 || r.Fishing.Success > 1 || r.MinimumDungeonSeconds > 3600 {
		return fmt.Errorf("invalid local gameplay rules")
	}
	for id, level := range r.Fishing.BaitLevels {
		if id == 0 || level < 1 || level > 10 {
			return fmt.Errorf("invalid bait level")
		}
	}
	for id, weight := range r.Fishing.FishWeights {
		if id == 0 || math.IsNaN(weight) || math.IsInf(weight, 0) || weight < 0 || weight > 1000000 {
			return fmt.Errorf("invalid fish weight")
		}
	}
	validate := func(rewards []GameplayReward) error {
		if len(rewards) > 100 {
			return fmt.Errorf("too many local rewards")
		}
		for _, reward := range rewards {
			if reward.ItemID == 0 || reward.Min < 1 || reward.Max < reward.Min || reward.Max > 1000000 {
				return fmt.Errorf("invalid local reward")
			}
		}
		return nil
	}
	if e := validate(r.RepeatRewards); e != nil {
		return e
	}
	for id, rule := range r.Dungeons {
		if id == 0 {
			return fmt.Errorf("invalid dungeon override")
		}
		if e := validate(rule.Rewards); e != nil {
			return e
		}
		for box, rewards := range rule.BoxRewards {
			if box == 0 || len(rewards) == 0 {
				return fmt.Errorf("invalid explicit chest reward")
			}
			if e := validate(rewards); e != nil {
				return e
			}
		}
	}
	return nil
}

type FishInfo struct {
	ID                  uint32
	ItemID              uint32
	NeedLevel           uint32
	IsShow              bool
	NeedShowbookItemID  uint32
	NewSizeType         int32
	NewFishClassifyType int32
	NewDayType          int32
	MinSize             float32
	MaxSize             float32
	FishAchieveRewards  []LifeReward
}
type FishEvent struct {
	ID                uint32
	FishingEventItems []struct {
		Index             uint32
		NewFishActionType int32
		NewFishEventType  int32
		TriggerTimeCoe    float64
		Param1            float64
		Param2            float64
	}
}
type FishingConfig struct {
	Fish   map[uint32]*FishInfo
	Events map[uint32]*FishEvent
	Ponds  map[uint32]bool
}

func (g *GameConfig) loadFishing() {
	g.loadLifeUtility()
	raw, e := os.ReadFile(filepath.Join(g.excelPath, "Fishing.json"))
	if e != nil {
		panic(e)
	}
	var tables struct {
		FishingInfo  struct{ Datas []*FishInfo }
		FishingEvent struct{ Datas []*FishEvent }
	}
	if e = json.Unmarshal(raw, &tables); e != nil {
		panic(e)
	}
	c := &FishingConfig{Fish: map[uint32]*FishInfo{}, Events: map[uint32]*FishEvent{}, Ponds: map[uint32]bool{}}
	for _, fish := range tables.FishingInfo.Datas {
		c.Fish[fish.ID] = fish
		for _, reward := range fish.FishAchieveRewards {
			g.Life[2].Rewards[reward.AchieveConditionID] = reward
		}
	}
	for _, event := range tables.FishingEvent.Datas {
		c.Events[event.ID] = event
	}
	raw, e = os.ReadFile(filepath.Join(g.excelPath, "FishPond.json"))
	if e != nil {
		panic(e)
	}
	var ponds struct {
		FishPond struct{ Datas []struct{ ID uint32 } }
	}
	if e = json.Unmarshal(raw, &ponds); e != nil {
		panic(e)
	}
	for _, pond := range ponds.FishPond.Datas {
		c.Ponds[pond.ID] = true
	}
	var levels excel.AllLevelDatas
	levelRaw, levelError := os.ReadFile(filepath.Join(g.excelPath, "Level.json"))
	if levelError != nil {
		panic(levelError)
	}
	if levelError = json.Unmarshal(levelRaw, &levels); levelError != nil {
		panic(levelError)
	}
	g.GameplayLevels = map[uint32]*excel.PlayerLevelConfigure{}
	for _, row := range levels.GetPlayerLevel().GetDatas() {
		g.GameplayLevels[uint32(row.ID)] = row
	}
	g.WorldLevels = map[uint32]*excel.WorldLevelConfigure{}
	for _, row := range levels.GetWorldLevel().GetDatas() {
		if row.Level >= 0 {
			g.WorldLevels[uint32(row.Level)] = row
		}
	}
	g.Fishing = c
	g.Gameplay, e = ReadGameplayRules(g.dataPath)
	if e != nil {
		panic(e)
	}
	// Migrate the distributed 0.12.0 fallback, including existing single-player
	// data directories. Other administrator overrides remain explicit overrides.
	if old, exists := g.Gameplay.Dungeons[120201]; exists && !old.Free && len(old.Rewards) == 1 && old.Rewards[0] == (GameplayReward{101, 1000, 1500}) {
		delete(g.Gameplay.Dungeons, 120201)
	}
	if old, exists := g.Gameplay.Dungeons[120101]; exists && !old.Free && len(old.Rewards) == 1 && old.Rewards[0] == (GameplayReward{190, 3, 5}) {
		delete(g.Gameplay.Dungeons, 120101)
	}
	if e := g.loadWeaponRewardEligibility(); e != nil {
		panic(e)
	}
}
func GetFishingConfig() *FishingConfig {
	if cc == nil {
		return nil
	}
	return cc.Fishing
}
func ReadGameplayRules(dataPath string) (*GameplayRules, error) {
	rules := DefaultGameplayRules()
	raw, err := os.ReadFile(filepath.Join(dataPath, "GameplayRules.json"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		decoder := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(rules); err != nil {
			return nil, err
		}
	}
	return rules, rules.Validate()
}

func GetGameplayRules() *GameplayRules {
	if cc == nil || cc.Gameplay == nil {
		return DefaultGameplayRules()
	}
	return cc.Gameplay
}

func GetGameplayPlayerLevel(id uint32) *excel.PlayerLevelConfigure {
	if cc == nil {
		return nil
	}
	return cc.GameplayLevels[id]
}

func GetWorldLevelConfigure(level uint32) *excel.WorldLevelConfigure {
	if cc == nil {
		return nil
	}
	return cc.WorldLevels[level]
}

func GetWorldLevelConfigurations() map[uint32]*excel.WorldLevelConfigure {
	if cc == nil {
		return nil
	}
	return cc.WorldLevels
}
