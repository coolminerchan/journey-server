package gdconf

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/protocol/proto"
	"os"
	"path/filepath"
)

type LifeMaterial struct {
	ItemID        uint32
	ItemCount     int64
	FoodItemID    uint32
	FoodItemCount int64
	NeedItemID    uint32
	NeedItemCount int64
}
type LifeReward struct {
	AchieveConditionID uint32
	RewardID           uint32
}
type LifeRule struct {
	AchieveConditionID uint32
	Proficiency        uint32
	CompleteLimit      uint64
}
type LifeRecipe struct {
	ID                       uint32
	IsShow                   bool
	NeedShowbookItemID       uint32
	NeedFormulaItemID        uint32
	CookLevel                uint32
	MakeLevel                uint32
	SpinLevel                uint32
	HandicraftLevel          uint32
	GatherLevel              uint32
	NeedTime                 int64
	NeedItemID               uint32
	NeedItemCount            int64
	OpeningTime              string
	ClosingTime              string
	SuccessfulProbability    float64
	GetItemID                uint32
	NewCookFoodType          int32
	NewMakeType              int32
	NewSpinType              int32
	NewHandicraftType        int32
	CookFoodItems            []LifeMaterial
	MakeItems                []LifeMaterial
	SpinItems                []LifeMaterial
	HandicraftItems          []LifeMaterial
	CookFoodQuestRewards     []LifeReward
	MakeAchieveRewards       []LifeReward
	SpinAchieveRewards       []LifeReward
	HandicraftAchieveRewards []LifeReward
	LifeGatherAchieveRewards []LifeReward
}

func (r *LifeRecipe) Level() uint32 {
	return max(r.CookLevel, r.MakeLevel, r.SpinLevel, r.HandicraftLevel, r.GatherLevel)
}
func (r *LifeRecipe) Materials() []LifeMaterial {
	out := append([]LifeMaterial{}, r.CookFoodItems...)
	out = append(out, r.MakeItems...)
	out = append(out, r.SpinItems...)
	return append(out, r.HandicraftItems...)
}
func (r *LifeRecipe) Rewards() []LifeReward {
	out := append([]LifeReward{}, r.CookFoodQuestRewards...)
	out = append(out, r.MakeAchieveRewards...)
	out = append(out, r.SpinAchieveRewards...)
	out = append(out, r.HandicraftAchieveRewards...)
	return append(out, r.LifeGatherAchieveRewards...)
}
func (r *LifeRecipe) Process() bool {
	return r.NewCookFoodType == 1 || r.NewMakeType == 1 || r.NewSpinType == 1 || r.NewHandicraftType == 1
}

type LifeLevel struct {
	ID                        uint32
	UpgradeLevelByProficiency uint32
	NeedItemID                uint32
	NeedItemCount             int64
	UpLevelNeedItemID         uint32
	UpLevelNeedItemCount      int64
	CookLevelQuest            []LifeRule
	MakeLevelAchieve          []LifeRule
	SpinLevelAchieve          []LifeRule
	HandicraftLevelAchieve    []LifeRule
	FishingLevelQuest         []LifeRule
	LifeGatherLevelAchieve    []LifeRule
}

func (l *LifeLevel) Rules() []LifeRule {
	out := append([]LifeRule{}, l.CookLevelQuest...)
	out = append(out, l.MakeLevelAchieve...)
	out = append(out, l.SpinLevelAchieve...)
	out = append(out, l.HandicraftLevelAchieve...)
	out = append(out, l.FishingLevelQuest...)
	return append(out, l.LifeGatherLevelAchieve...)
}

type LifeSkillLevel struct {
	Level                  uint32
	NewLifeSpellEffectType int32
	SpellParam1            float64
	SpellParam2            float64
	Param1                 float64
	Param2                 float64
	NeedCookLevel          uint32
	NeedMakeLevel          uint32
	NeedSpinLevel          uint32
	NeedHandicraftLevel    uint32
	NeedFishLevel          uint32
	NeedGatherLevel        uint32
	NeedTime               int64
	NeedCurrencyID         uint32
	NeedCurrencyCount      int64
	CookNeedItem           []LifeMaterial
	MakeNeedItem           []LifeMaterial
	SpinNeedItem           []LifeMaterial
	HandicraftNeedItem     []LifeMaterial
	FishingNeedItem        []LifeMaterial
	LifeGatherNeedItem     []LifeMaterial
}

func (l *LifeSkillLevel) RequiredLevel() uint32 {
	return max(l.NeedCookLevel, l.NeedMakeLevel, l.NeedSpinLevel, l.NeedHandicraftLevel, l.NeedFishLevel, l.NeedGatherLevel)
}
func (l *LifeSkillLevel) Materials() []LifeMaterial {
	out := append([]LifeMaterial{}, l.CookNeedItem...)
	out = append(out, l.MakeNeedItem...)
	out = append(out, l.SpinNeedItem...)
	out = append(out, l.HandicraftNeedItem...)
	out = append(out, l.FishingNeedItem...)
	return append(out, l.LifeGatherNeedItem...)
}

type LifeConfig struct {
	Recipes map[uint32]*LifeRecipe
	Levels  map[uint32]*LifeLevel
	Skills  map[uint32]map[uint32]*LifeSkillLevel
	Rewards map[uint32]LifeReward
}

func ReadLifeConfig(filename, prefix, recipeTable string) (*LifeConfig, error) {
	raw, e := os.ReadFile(filename)
	if e != nil {
		return nil, e
	}
	var tables map[string]struct{ Datas []json.RawMessage }
	if e = json.Unmarshal(raw, &tables); e != nil {
		return nil, e
	}
	config := &LifeConfig{Recipes: map[uint32]*LifeRecipe{}, Levels: map[uint32]*LifeLevel{}, Skills: map[uint32]map[uint32]*LifeSkillLevel{}, Rewards: map[uint32]LifeReward{}}
	for _, raw := range tables[recipeTable].Datas {
		r := &LifeRecipe{}
		if e = json.Unmarshal(raw, r); e != nil {
			return nil, e
		}
		if r.ID == 0 || config.Recipes[r.ID] != nil {
			return nil, fmt.Errorf("duplicate production recipe")
		}
		config.Recipes[r.ID] = r
		for _, reward := range r.Rewards() {
			config.Rewards[reward.AchieveConditionID] = reward
		}
	}
	levelTable := prefix + "Level"
	if prefix == "LifeGather" {
		levelTable = "LifeGather"
	}
	for _, raw := range tables[levelTable].Datas {
		l := &LifeLevel{}
		if e = json.Unmarshal(raw, l); e != nil {
			return nil, e
		}
		config.Levels[l.ID] = l
	}
	for _, raw := range tables[prefix+"Spell"].Datas {
		var row map[string]json.RawMessage
		if e = json.Unmarshal(raw, &row); e != nil {
			return nil, e
		}
		var id uint32
		if e = json.Unmarshal(row["ID"], &id); e != nil {
			return nil, e
		}
		var levels []*LifeSkillLevel
		if e = json.Unmarshal(row[prefix+"SpellItems"], &levels); e != nil {
			return nil, e
		}
		config.Skills[id] = map[uint32]*LifeSkillLevel{}
		for _, l := range levels {
			config.Skills[id][l.Level] = l
		}
	}
	return config, nil
}
func (g *GameConfig) loadLife() {
	g.Life = map[proto.LifeType]*LifeConfig{}
	for _, entry := range []struct {
		kind                  proto.LifeType
		file, prefix, recipes string
	}{
		{1, "Cooking.json", "Cook", "CookFood"}, {2, "Fishing.json", "Fishing", ""}, {3, "Make.json", "Make", "MakeItem"}, {4, "Handicraft.json", "Handicraft", "HandicraftItem"}, {5, "Spin.json", "Spin", "SpinItem"}, {6, "LifeGather.json", "LifeGather", "LifeGatherItem"},
	} {
		c, e := ReadLifeConfig(filepath.Join(g.excelPath, entry.file), entry.prefix, entry.recipes)
		if e != nil {
			panic(e)
		}
		g.Life[entry.kind] = c
	}
}
func GetLifeConfig(kind proto.LifeType) *LifeConfig {
	if cc == nil {
		return nil
	}
	return cc.Life[kind]
}
