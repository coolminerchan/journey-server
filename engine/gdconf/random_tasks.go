package gdconf

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"google.golang.org/protobuf/encoding/protojson"
	"gucooing/lolo/protocol/excel"
)

// The four-slot schedule and its daily reset are a local rule. Archived
// PlayerDailyTask has no date and is never used as today's entitlement.
type RandomTaskDefinition struct {
	QuestID, ConditionID, Target, RewardID uint32
	Kind                                   int32
	Params                                 []int32
}
type RandomTaskCatalog struct {
	Exchange         []*excel.DailyTaskRewardConfigure
	ExchangeRewardID uint32
	Tasks            map[uint32]RandomTaskDefinition
	Unsupported      map[uint32]int32
}

// Only existing positive-result hooks are eligible for a new local task.
// Other catalog rows remain in the source archive, without invented progress.
func RandomTaskKindSupported(kind int32) bool {
	switch kind {
	case 2, 3, 26, 75, 80, 81, 85, 86, 104, 119:
		return true
	}
	return false
}

func (g *GameConfig) loadRandomTasks() error {
	raw, err := os.ReadFile(filepath.Join(g.excelPath, "DailyTask.json"))
	if err != nil {
		return err
	}
	table := &excel.AllDailyTaskDatas{}
	if err = protojson.Unmarshal(raw, table); err != nil {
		return err
	}
	c := &RandomTaskCatalog{Tasks: map[uint32]RandomTaskDefinition{}, Unsupported: map[uint32]int32{}}
	for _, row := range table.GetDailyTaskReward().GetDatas() {
		if row == nil || row.ID != int32(len(c.Exchange)+1) || row.CostItemID != 124 || row.CostItemNum <= 0 || row.CostItemNum > 1000000 || row.Step < 1 || row.Step > 5 {
			return fmt.Errorf("DailyTask exchange row is invalid")
		}
		c.Exchange = append(c.Exchange, row)
	}
	if len(c.Exchange) != 21 {
		return fmt.Errorf("DailyTask exchange expects 21 configured stages")
	}
	global := g.Excel.GlobalConfig.GlobalConfigKey["MoonStone_ChangeReward"]
	if global == nil || len(global.Values) != 1 {
		return fmt.Errorf("DailyTask exchange reward missing")
	}
	id, err := strconv.ParseUint(global.Values[0], 10, 32)
	if err != nil || id == 0 {
		return fmt.Errorf("DailyTask exchange reward invalid")
	}
	c.ExchangeRewardID = uint32(id)
	pool := g.Excel.Reward.Pools[c.ExchangeRewardID]
	if pool == nil || len(pool.RewardPoolGroup) != 1 {
		return fmt.Errorf("DailyTask exchange reward pool invalid")
	}
	items := g.Excel.Reward.PoolItems[uint32(pool.RewardPoolGroup[0].RewardPoolGroupID)]
	if items == nil || len(items.RewardItemPoolGroup) != 1 {
		return fmt.Errorf("DailyTask exchange reward items invalid")
	}
	r := items.RewardItemPoolGroup[0]
	if r.ItemID != 125 || r.ItemMinCount != 1 || r.ItemMaxCount != 1 || len(r.NeedItems) != 0 {
		return fmt.Errorf("DailyTask exchange must grant the configured one wish stone")
	}
	for id, q := range g.Excel.Quest.QuestInfos {
		if q.Config.NewType != 7 {
			continue
		}
		if q.Config.LimitNum != 1 || q.Config.IsImmedReward || q.Config.FirstReward != 0 || q.Config.Reward <= 0 || q.ConditionSetGroup == nil || len(q.ConditionSetGroup.QuestConditionSet) != 1 {
			c.Unsupported[id] = -1
			continue
		}
		set := q.ConditionSetGroup.QuestConditionSet[0]
		if len(set.AchieveConditionID) != 1 || len(set.ResourceID) != 0 {
			c.Unsupported[id] = -1
			continue
		}
		rule := g.Excel.Achieve.AchieveMap[uint32(set.AchieveConditionID[0])]
		if rule == nil || rule.CountParam <= 0 || rule.CountParam > 1000000 || len(rule.Param) > 1 {
			c.Unsupported[id] = -1
			continue
		}
		if !RandomTaskKindSupported(rule.NewAchieveCondition) {
			c.Unsupported[id] = rule.NewAchieveCondition
			continue
		}
		c.Tasks[id] = RandomTaskDefinition{QuestID: id, ConditionID: uint32(rule.ID), Target: uint32(rule.CountParam), RewardID: uint32(q.Config.Reward), Kind: rule.NewAchieveCondition, Params: append([]int32(nil), rule.Param...)}
	}
	if len(c.Tasks) < 4 {
		return fmt.Errorf("DailyTask has fewer than four supported positive-result tasks")
	}
	g.RandomTasks = c
	return nil
}

func GetRandomTasks() *RandomTaskCatalog {
	if cc == nil {
		return nil
	}
	return cc.RandomTasks
}
