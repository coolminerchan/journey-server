package game

import (
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"maps"
	"math/rand/v2"
)

func dungeonFee(cfg *excel.DungeonConfigure) (map[uint32]int64, error) {
	if gdconf.GetGameplayRules().Dungeons[uint32(cfg.ID)].Free || cfg.ItemNum == 0 {
		return nil, nil
	}
	if cfg.ItemNum < 0 || cfg.ItemID <= 0 || gdconf.GetItemConfigure(uint32(cfg.ItemID)) == nil {
		return nil, fmt.Errorf("dungeon %d fee configuration invalid", cfg.ID)
	}
	return map[uint32]int64{uint32(cfg.ItemID): int64(cfg.ItemNum)}, nil
}

func specifiedPaidBox(cfg *excel.DungeonConfigure, box *model.TreasureBox) bool {
	if cfg.NewConsumptionMode != 3 {
		return false
	}
	row := gdconf.GetTreasureBoxConfigure(box.BoxId)
	return row != nil && row.NewTreasureBoxRewardType == cfg.NewTreasureBoxRewardType
}

// Activity-ticket boxes need an explicit reward binding. A task/first-clear
// RewardID is not evidence for a box payout, and never substitutes for it.
func (g *Game) specifiedDungeonBox(s *model.Player, run *model.DungeonRun, cfg *excel.DungeonConfigure, box *model.TreasureBox) ([]*proto.ItemDetail, proto.StatusCode) {
	specs, exists := gdconf.GetGameplayRules().Dungeons[run.ID].BoxRewards[box.BoxId]
	if !exists || len(specs) == 0 {
		reportRewardFailure("specified activity chest", fmt.Errorf("dungeon %d chest %d has no explicit reward binding; ticket retained", cfg.ID, box.BoxId))
		return nil, proto.StatusCode_StatusCode_ModuleClose
	}
	drop := run.Drops[100000+box.BoxId]
	fresh := drop == nil
	var staged model.DungeonRun
	if fresh {
		stacks, gear, err := model.PrepareGameplayItems(specs, rand.Int64N)
		if err != nil {
			reportRewardFailure("specified paid chest", err)
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		drop = model.NewDungeonDrop(100000+box.BoxId, stacks, gear)
		staged = *run
		staged.Drops = maps.Clone(run.Drops)
		if staged.Drops == nil {
			staged.Drops = map[uint32]*model.DungeonDrop{}
		}
		if !(&model.Player{DungeonRun: &staged}).AddDungeonDrop(drop) {
			return nil, proto.StatusCode_StatusCode_SysErr
		}
	}
	if err := model.ValidateGameplayRewardGear(drop.Gear()); err != nil {
		reportRewardFailure("specified paid chest", err)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	pending := 0
	for i := range drop.Items(proto.PackType_PackType_TempPack) {
		if !drop.Granted[i] && !drop.Selected[i] && !drop.Picked && !drop.Discarded[i] {
			pending++
		}
	}
	if pending == 0 {
		return nil, 1
	}
	costs, err := dungeonFee(cfg)
	if err != nil {
		reportRewardFailure("specified paid chest fee", err)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if box.FeePaid {
		costs = nil
	}
	commit := func() {
		if fresh {
			run.NextSlot, run.NextTemp = staged.NextSlot, staged.NextTemp
			run.Drops = staged.Drops
		}
		box.FeePaid = true
	}
	if run.Receipt != nil {
		items, changed, status := s.GrantDungeonDropWithCosts(drop, -1, costs, commit)
		if status == 1 {
			g.notifyDungeonRewards(s, changed)
		}
		return items, status
	}
	if len(run.TempPack().ItemInfos)+pending > 30 {
		return nil, proto.StatusCode_StatusCode_TempPackIsFull
	}
	var items []*proto.ItemDetail
	_, changed, status := s.GameplayTransaction(costs, nil, nil, func() { commit(); items = drop.Pick(-1) })
	if status == 1 {
		s.SetActiveTime()
		g.notifyDungeonRewards(s, changed)
	}
	return items, status
}
