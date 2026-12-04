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
	"strconv"
)

// This is an explicit local restoration policy. The client proves that the
// first column is a reward multiplier, but does not prove the other columns'
// official meaning. WeekLimit/DayLimit are this instance's declared rule.
type DailyQuestBonusDefinition struct {
	GlobalID   uint32   `json:"global_id"`
	Multiplier uint32   `json:"multiplier"`
	WeekLimit  uint32   `json:"week_limit"`
	DayLimit   uint32   `json:"day_limit"`
	Raw        []uint32 `json:"raw"`
}

type DailyQuestDefinition struct {
	QuestID, ConditionID uint32
	Kind                 int32
	Target               uint64
	Params               []int32
	RewardID             uint32
	Rewards              []GameplayReward
	Supported            bool
	UnsupportedReason    string
}

type DailyQuestCatalog struct {
	MaxActive          uint32
	FallbackMultiplier uint32
	Quests             map[uint32]*DailyQuestDefinition
	IDs                []uint32
	SupportedIDs       []uint32
	Unsupported        map[uint32]int32
	BonusRows          [3]DailyQuestBonusDefinition
}

type dailyQuestPolicy struct {
	Version            uint32                      `json:"version"`
	Source             string                      `json:"source"`
	TableSHA256        map[string]string           `json:"table_sha256"`
	MaxActive          uint32                      `json:"max_active"`
	FallbackMultiplier uint32                      `json:"fallback_multiplier"`
	BonusRows          []DailyQuestBonusDefinition `json:"bonus_rows"`
	SupportedKinds     []int32                     `json:"supported_kinds"`
}

func DailyQuestKindSupported(kind int32) bool {
	switch kind {
	case 3, 22, 26, 38, 46, 47, 48, 49, 50, 51, 61, 62, 63, 64, 65, 66, 75, 80, 85, 86:
		return true
	}
	return false
}

// LoadDailyQuestCatalog reads already loaded tables and a small SHA-bound
// policy. It never observes a player, creates a schedule or grants a reward.
// The override keeps isolated verification separate from live Resource files.
func LoadDailyQuestCatalog(g *GameConfig) (*DailyQuestCatalog, error) {
	if g == nil || g.Excel == nil || g.Excel.Quest == nil || g.Excel.Achieve == nil || g.Excel.GlobalConfig == nil || g.Excel.Reward == nil || g.Excel.Item == nil {
		return nil, fmt.Errorf("daily quest tables are not loaded")
	}
	path := os.Getenv("JOURNEY_DAILY_QUEST_POLICY")
	if path == "" {
		path = filepath.Join(g.configPath, "DailyQuestPolicy.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) > 65536 {
		return nil, fmt.Errorf("daily quest policy is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy dailyQuestPolicy
	if err = decoder.Decode(&policy); err != nil {
		return nil, err
	}
	var tail any
	if decoder.Decode(&tail) != io.EOF || policy.Version != 1 || policy.Source != "local-daily-quest-restoration" || policy.FallbackMultiplier != 1 || policy.MaxActive == 0 || policy.MaxActive > 20 || len(policy.BonusRows) != 3 || len(policy.TableSHA256) != 5 {
		return nil, fmt.Errorf("invalid daily quest policy")
	}
	for _, name := range []string{"GlobalConfig.json", "Quest.json", "Achieve.json", "Reward.json", "Item.json"} {
		body, e := os.ReadFile(filepath.Join(g.excelPath, name))
		if e != nil {
			return nil, e
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != policy.TableSHA256[name] {
			return nil, fmt.Errorf("daily quest table SHA mismatch: %s", name)
		}
	}
	wantKinds := []int32{3, 22, 26, 38, 46, 47, 48, 49, 50, 51, 61, 62, 63, 64, 65, 66, 75, 80, 85, 86}
	if !slices.Equal(policy.SupportedKinds, wantKinds) {
		return nil, fmt.Errorf("daily quest policy includes an unsupported event kind")
	}
	globalValues := func(key string, id int32, size int) ([]uint32, error) {
		row := g.Excel.GlobalConfig.GlobalConfigKey[key]
		if row == nil || row.ID != id || len(row.Values) != size {
			return nil, fmt.Errorf("daily quest global binding missing: %s", key)
		}
		values := make([]uint32, size)
		for i, value := range row.Values {
			n, e := strconv.ParseUint(value, 10, 32)
			if e != nil || n == 0 || n > 1000000 {
				return nil, fmt.Errorf("daily quest global value invalid: %s", key)
			}
			values[i] = uint32(n)
		}
		return values, nil
	}
	max, err := globalValues("DayFiveQuestMaxNum", 1301, 1)
	if err != nil {
		return nil, err
	}
	if max[0] != policy.MaxActive {
		return nil, fmt.Errorf("daily quest maximum active binding mismatch")
	}
	catalog := &DailyQuestCatalog{MaxActive: policy.MaxActive, FallbackMultiplier: policy.FallbackMultiplier, Quests: map[uint32]*DailyQuestDefinition{}, Unsupported: map[uint32]int32{}}
	for i, key := range []string{"DayFiveQuestBonus1", "DayFiveQuestBonus2", "DayFiveQuestBonus3"} {
		values, e := globalValues(key, int32(1303+i), 3)
		if e != nil {
			return nil, e
		}
		rule := policy.BonusRows[i]
		if rule.GlobalID != uint32(1303+i) || !slices.Equal(rule.Raw, values) || rule.Multiplier != values[0] || rule.WeekLimit != values[1] || rule.DayLimit != values[2] || rule.DayLimit > rule.WeekLimit || rule.Multiplier > 1000 {
			return nil, fmt.Errorf("daily quest local tier binding mismatch: %s", key)
		}
		rule.Raw = append([]uint32(nil), values...)
		catalog.BonusRows[i] = rule
	}
	for id, quest := range g.Excel.Quest.QuestInfos {
		if quest == nil || quest.Config == nil || quest.Config.NewType != 4 {
			continue
		}
		q := quest.Config
		if id == 0 || q.ID <= 0 || uint32(q.ID) != id || q.LimitNum != 1 || q.IsImmedReward || q.FirstReward != 0 || q.Reward <= 0 || quest.ConditionSetGroup == nil || len(quest.ConditionSetGroup.QuestConditionSet) != 1 {
			return nil, fmt.Errorf("daily quest structure invalid: %d", id)
		}
		set := quest.ConditionSetGroup.QuestConditionSet[0]
		if set == nil || len(set.AchieveConditionID) != 1 || set.AchieveConditionID[0] <= 0 || len(set.ResourceID) != 0 {
			return nil, fmt.Errorf("daily quest condition set invalid: %d", id)
		}
		condition := g.Excel.Achieve.AchieveMap[uint32(set.AchieveConditionID[0])]
		if condition == nil || condition.ID != set.AchieveConditionID[0] || condition.CountParam <= 0 || condition.CountParam > 1000000 || len(condition.Param) > 1 || len(condition.Param) == 1 && (condition.NewAchieveCondition != 3 || condition.Param[0] <= 0) {
			return nil, fmt.Errorf("daily quest condition invalid: %d", id)
		}
		pool := g.Excel.Reward.Pools[uint32(q.Reward)]
		if pool == nil || len(pool.RewardPoolGroup) != 1 || pool.RewardPoolGroup[0] == nil {
			return nil, fmt.Errorf("daily quest reward pool invalid: %d", id)
		}
		items := g.Excel.Reward.PoolItems[uint32(pool.RewardPoolGroup[0].RewardPoolGroupID)]
		if items == nil || len(items.RewardItemPoolGroup) != 1 || items.RewardItemPoolGroup[0] == nil {
			return nil, fmt.Errorf("daily quest reward item group invalid: %d", id)
		}
		item := items.RewardItemPoolGroup[0]
		currency := g.Excel.Item.ItemMap[uint32(item.ItemID)]
		if item.ItemID != 109 || currency == nil || currency.NewBagItemTag != 9 || item.ItemMinCount <= 0 || item.ItemMinCount > 1000000 || item.ItemMinCount != item.ItemMaxCount || len(item.NeedItems) != 0 {
			return nil, fmt.Errorf("daily quest must have the configured fixed cat-coin reward: %d", id)
		}
		def := &DailyQuestDefinition{QuestID: id, ConditionID: uint32(condition.ID), Kind: condition.NewAchieveCondition, Target: uint64(condition.CountParam), Params: append([]int32(nil), condition.Param...), RewardID: uint32(q.Reward), Rewards: []GameplayReward{{ItemID: uint32(item.ItemID), Min: int64(item.ItemMinCount), Max: int64(item.ItemMaxCount)}}, Supported: DailyQuestKindSupported(condition.NewAchieveCondition)}
		if !def.Supported {
			def.UnsupportedReason = fmt.Sprintf("no verified positive-result hook for condition kind %d", def.Kind)
			catalog.Unsupported[id] = def.Kind
		} else {
			catalog.SupportedIDs = append(catalog.SupportedIDs, id)
		}
		catalog.Quests[id] = def
		catalog.IDs = append(catalog.IDs, id)
	}
	slices.Sort(catalog.IDs)
	slices.Sort(catalog.SupportedIDs)
	if len(catalog.IDs) != 22 || len(catalog.SupportedIDs) < int(catalog.MaxActive) {
		return nil, fmt.Errorf("daily quest catalogue coverage is invalid")
	}
	return catalog, nil
}
