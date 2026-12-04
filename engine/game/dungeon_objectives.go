package game

import (
	"slices"

	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Combat instances restart on a new entry; the configured dungeon objectives
// and unique collected coins/boxes belong to the player's dungeon history.
// Optional rows are still progress rows even when not required for settlement.
func dungeonHistoryTasks(p *model.Player, parent, dungeon uint32) ([]*proto.Achieve, bool) {
	cfg := gdconf.GetDungeonConfigure(dungeon)
	if cfg == nil {
		return nil, false
	}
	run := p.DungeonRun
	if run == nil || run.ID != dungeon || run.Parent != parent {
		run = &model.DungeonRun{ID: dungeon, Parent: parent}
	}
	rows, _ := dungeonTaskRows(run, cfg, true)
	info := p.Dungeon.LookupDungeonInScene(parent, dungeon)
	if info == nil {
		info = &model.DungeonInfo{}
	}
	coins := map[uint32]bool{}
	for _, id := range info.Coins {
		coins[id] = true
	}
	for id, picked := range run.Coins {
		if picked {
			coins[id] = true
		}
	}
	knownCoins := 0
	if scene := gdconf.GetDungeonSceneInfo(dungeon); scene != nil {
		for _, coin := range scene.Info.GetCoinInfos() {
			if coin.Index >= 0 && coins[uint32(coin.Index)] {
				knownCoins++
			}
		}
	}
	quest := gdconf.GetDungeonQuestConfigure(uint32(cfg.DengeonQuestID))
	active := map[uint32]bool{}
	if quest != nil {
		for _, row := range quest.DungeonQuestGroupInfo {
			active[uint32(row.AchieveConditionID)] = row.Active
		}
	}
	complete := true
	for _, row := range rows {
		rule := gdconf.GetAchieveConfigure(row.AchieveId)
		row.Count = max(row.Count, info.ObjectiveCounts[row.AchieveId])
		if rule != nil && rule.NewAchieveCondition == 34 {
			row.Count = max(row.Count, uint64(knownCoins))
		}
		if rule == nil || rule.CountParam <= 0 {
			if active[row.AchieveId] {
				complete = false
			}
			continue
		}
		if info.AllTaskFinished && active[row.AchieveId] {
			row.Count = max(row.Count, uint64(rule.CountParam))
		}
		row.Count = min(row.Count, uint64(rule.CountParam))
		if active[row.AchieveId] && row.Count < uint64(rule.CountParam) {
			complete = false
		}
	}
	return rows, complete
}

// Called only inside an enclosing synchronous reward snapshot. Old run facts
// seed a missing ledger once; no source archive or paid receipt is rewritten.
func checkpointDungeonObjectives(p *model.Player) *model.DungeonInfo {
	run := p.DungeonRun
	if run == nil {
		return nil
	}
	info := p.GetDungeonModel().GetDungeonInScene(run.Parent, run.ID)
	if info.ObjectiveCounts == nil {
		rows, _ := dungeonHistoryTasks(p, run.Parent, run.ID)
		info.ObjectiveCounts = map[uint32]uint64{}
		for _, row := range rows {
			info.ObjectiveCounts[row.AchieveId] = row.Count
		}
	}
	if info.ObjectiveBoxes == nil {
		info.ObjectiveBoxes = map[uint32]bool{}
		for id, opened := range run.Boxes {
			if opened {
				info.ObjectiveBoxes[id] = true
			}
		}
	}
	for index, picked := range run.Coins {
		if picked && !slices.Contains(info.Coins, index) {
			info.Coins = append(info.Coins, index)
		}
	}
	slices.Sort(info.Coins)
	return info
}

func refreshDungeonUniqueObjectives(p *model.Player, info *model.DungeonInfo) {
	if info == nil || p.DungeonRun == nil {
		return
	}
	cfg := gdconf.GetDungeonConfigure(p.DungeonRun.ID)
	if cfg == nil {
		return
	}
	quest := gdconf.GetDungeonQuestConfigure(uint32(cfg.DengeonQuestID))
	if quest == nil {
		return
	}
	for _, row := range quest.DungeonQuestGroupInfo {
		id := uint32(row.AchieveConditionID)
		rule := gdconf.GetAchieveConfigure(id)
		if rule == nil || rule.CountParam <= 0 || len(rule.Param) == 0 || uint32(rule.Param[0]) != p.DungeonRun.ID {
			continue
		}
		count := uint64(0)
		switch rule.NewAchieveCondition {
		case 34:
			rows, _ := dungeonHistoryTasks(p, p.DungeonRun.Parent, p.DungeonRun.ID)
			for _, value := range rows {
				if value.AchieveId == id {
					count = value.Count
				}
			}
		case 167:
			if len(rule.Param) != 2 {
				continue
			}
			for boxID, opened := range info.ObjectiveBoxes {
				box := gdconf.GetTreasureBoxConfigure(boxID)
				if opened && box != nil && box.NewTreasureBoxRewardType == rule.Param[1] {
					count++
				}
			}
		default:
			continue
		}
		info.ObjectiveCounts[id] = min(uint64(rule.CountParam), max(info.ObjectiveCounts[id], count))
	}
}

func advanceDungeonKillObjectives(p *model.Player, info *model.DungeonInfo, monster uint32, tag int32) {
	if info == nil || p.DungeonRun == nil {
		return
	}
	cfg := gdconf.GetDungeonConfigure(p.DungeonRun.ID)
	if cfg == nil {
		return
	}
	quest := gdconf.GetDungeonQuestConfigure(uint32(cfg.DengeonQuestID))
	if quest == nil {
		return
	}
	for _, row := range quest.DungeonQuestGroupInfo {
		id := uint32(row.AchieveConditionID)
		rule := gdconf.GetAchieveConfigure(id)
		if rule == nil || rule.CountParam <= 0 || len(rule.Param) != 2 || uint32(rule.Param[0]) != p.DungeonRun.ID {
			continue
		}
		if rule.NewAchieveCondition == 41 && rule.Param[1] == tag || rule.NewAchieveCondition == 42 && uint32(rule.Param[1]) == monster {
			info.ObjectiveCounts[id] = min(uint64(rule.CountParam), info.ObjectiveCounts[id]+1)
		}
	}
}
