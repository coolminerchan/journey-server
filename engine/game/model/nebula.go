package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"slices"
	"sort"
)

func (s *Player) NebulaView() *proto.AbilityBadgeListRsp {
	out := &proto.AbilityBadgeListRsp{Status: 1}
	if s.Progress != nil && s.Progress.World != nil && s.Progress.World.Nebula != nil {
		out = pb.Clone(s.Progress.World.Nebula).(*proto.AbilityBadgeListRsp)
	}
	out.Status = 1
	seen := map[uint32]*proto.Achieve{}
	for _, row := range out.AbilityBadgeAchieves {
		if row != nil {
			seen[row.AchieveId] = row
		}
	}
	c := gdconf.GetPreservedWorld()
	if c == nil {
		return out
	}
	for _, area := range c.Areas {
		for _, task := range c.Tasks[area.RewardQuestID].StoneRewardQuestDataGroupInfo {
			id := task.AchieveConditionID
			row := seen[id]
			if row == nil {
				row = &proto.Achieve{AchieveId: id}
				seen[id] = row
				out.AbilityBadgeAchieves = append(out.AbilityBadgeAchieves, row)
			}
			rule := gdconf.GetAchieveConfigure(id)
			if rule == nil {
				continue
			}
			for _, scene := range rule.Param {
				row.Count = max(row.Count, s.observedMoonCount(uint32(scene), rule.NewAchieveCondition))
			}
			if rule.NewAchieveCondition == int32(proto.EAchieveCondition_EAchieveCondition_ItemNum) {
				for _, item := range rule.Param {
					if v := s.GetItemModel().GetItemBaseInfo(uint32(item)); v != nil && v.Num > 0 {
						row.Count = max(row.Count, uint64(v.Num))
					}
				}
			}
			if rule.NewAchieveCondition == int32(proto.EAchieveCondition_EAchieveCondition_PlayerLv) {
				if s.GameplayLevel != nil {
					row.Count = max(row.Count, uint64(s.GameplayLevel.Level))
				} else if v, ok := db.GetGameBasic(s.UserId); ok {
					row.Count = max(row.Count, uint64(v.Level))
				}
			}
		}
	}
	sort.SliceStable(out.AbilityBadgeAchieves, func(i, j int) bool {
		return out.AbilityBadgeAchieves[i].GetAchieveId() < out.AbilityBadgeAchieves[j].GetAchieveId()
	})
	return out
}

func (s *Player) nebulaCount(id uint32) uint64 {
	for _, a := range s.NebulaState().AbilityBadgeAchieves {
		if a.GetAchieveId() == id {
			return a.Count
		}
	}
	return 0
}

// Materialize actual personal lower bounds only within a durable shadow. Empty
// catalogue rows stay presentation-only, and imported counts/claims never fall.
func (s *Player) HydrateNebulaObserved() {
	rows := map[uint32]*proto.Achieve{}
	if s.Progress != nil && s.Progress.World != nil && s.Progress.World.Nebula != nil {
		for _, row := range s.Progress.World.Nebula.AbilityBadgeAchieves {
			if row != nil {
				rows[row.AchieveId] = row
			}
		}
	}
	for _, view := range s.NebulaView().AbilityBadgeAchieves {
		if view == nil || view.Count == 0 {
			continue
		}
		row := rows[view.AchieveId]
		if row != nil && row.Count >= view.Count {
			continue
		}
		if row == nil {
			row = &proto.Achieve{AchieveId: view.AchieveId}
			s.NebulaState().AbilityBadgeAchieves = append(s.NebulaState().AbilityBadgeAchieves, row)
			rows[row.AchieveId] = row
		}
		row.Count = view.Count
		// Reading an existing personal lower bound is not a newly completed
		// task. The full list returns these counts without replaying toasts.
	}
}
func (s *Player) nebulaComplete(id uint32) bool {
	r := gdconf.GetAchieveConfigure(id)
	if r == nil || r.CountParam <= 0 {
		return false
	}
	count := s.nebulaCount(id)
	for _, row := range s.NebulaView().AbilityBadgeAchieves {
		if row.GetAchieveId() == id {
			count = max(count, row.Count)
		}
	}
	if r.NewAchieveCondition == int32(proto.EAchieveCondition_EAchieveCondition_ItemNum) {
		for _, id := range r.Param {
			if item := s.GetItemModel().GetItemBaseInfo(uint32(id)); item != nil && item.Num > 0 {
				count = max(count, uint64(item.Num))
			}
		}
	}
	if r.NewAchieveCondition == int32(proto.EAchieveCondition_EAchieveCondition_PlayerLv) {
		if s.GameplayLevel != nil {
			count = max(count, uint64(s.GameplayLevel.Level))
		} else if basic, ok := db.GetGameBasic(s.UserId); ok {
			count = max(count, uint64(basic.Level))
		}
	}
	return count >= uint64(r.CountParam)
}
func (s *Player) RecordNebulaEvent(condition int32, param uint32, amount uint64) {
	c := gdconf.GetPreservedWorld()
	if c == nil || amount == 0 {
		return
	}
	ids := map[uint32]bool{}
	for _, area := range c.Areas {
		for _, task := range c.Tasks[area.RewardQuestID].StoneRewardQuestDataGroupInfo {
			ids[task.AchieveConditionID] = true
		}
		for _, node := range c.Boards[area.UnlockID].StoneUnlockDataGroupInfo {
			for _, id := range node.UnlockAchieveID {
				ids[id] = true
			}
		}
	}
	for id := range ids {
		rule := gdconf.GetAchieveConfigure(id)
		if rule == nil || rule.NewAchieveCondition != condition {
			continue
		}
		if len(rule.Param) > 0 {
			matched := false
			for _, v := range rule.Param {
				matched = matched || uint32(v) == param
			}
			if !matched {
				continue
			}
		}
		n := s.NebulaState()
		var row *proto.Achieve
		for _, v := range n.AbilityBadgeAchieves {
			if v.GetAchieveId() == id {
				row = v
				break
			}
		}
		if row == nil {
			row = &proto.Achieve{AchieveId: id}
			n.AbilityBadgeAchieves = append(n.AbilityBadgeAchieves, row)
		}
		before := row.Count
		row.Count += min(amount, math.MaxUint64-row.Count)
		// Some handlers record after changing the underlying collection. Its
		// post-event total is a lower bound, not an extra increment to add again.
		for _, scene := range rule.Param {
			row.Count = max(row.Count, s.observedMoonCount(uint32(scene), condition))
		}
		// The client treats an above-target AchieveNotice as a completion
		// announcement. Continue accumulating after completion, but only
		// notify live progress while this unclaimed task was still unfinished.
		if row.Count != before && rule.CountParam > 0 && before < uint64(rule.CountParam) &&
			!slices.Contains(n.AbilityBadgeRewardAchieveIds, id) {
			if s.NebulaDirty == nil {
				s.NebulaDirty = map[uint32]bool{}
			}
			s.NebulaDirty[id] = true
		}
		s.SetActiveTime()
	}
}
func (s *Player) ActivateNebula(page, box uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	c := gdconf.GetPreservedWorld()
	if c == nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	area, ok := c.Areas[page]
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	var node *gdconf.NebulaNode
	for _, row := range c.Boards[area.UnlockID].StoneUnlockDataGroupInfo {
		if row.BoxID == box {
			copy := row
			node = &copy
			break
		}
	}
	if node == nil || node.IconID == 0 || node.ItemID == 0 || node.ItemCount <= 0 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	state := s.NebulaPage(page)
	if slices.Contains(state.ActiveBoxIds, box) {
		return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
	}
	if len(node.RelateBoxIDs) > 0 {
		linked := false
		for _, id := range node.RelateBoxIDs {
			linked = linked || slices.Contains(state.ActiveBoxIds, id)
		}
		if !linked {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
	}
	for _, id := range node.UnlockAchieveID {
		if !s.nebulaComplete(id) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
	}
	return s.ActivityTransaction(map[uint32]int64{node.ItemID: node.ItemCount}, nil, func(copy *Player) proto.StatusCode {
		p := copy.NebulaPage(page)
		p.ActiveBoxIds = unionIDs(p.ActiveBoxIds, []uint32{box})
		copy.RecordActivityEvent(125, box, 1)
		return 1
	})
}
func (s *Player) ClaimNebulaPage(page uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	c := gdconf.GetPreservedWorld()
	if c == nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	area, ok := c.Areas[page]
	if !ok || area.UnlockItemID == 0 || area.UnlockCount == 0 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	state := s.NebulaPage(page)
	if state.IsReward {
		return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
	}
	valid := map[uint32]bool{}
	for _, n := range c.Boards[area.UnlockID].StoneUnlockDataGroupInfo {
		if n.IconID > 0 && n.ItemID > 0 {
			valid[n.BoxID] = true
		}
	}
	count := uint32(0)
	seen := map[uint32]bool{}
	for _, id := range state.ActiveBoxIds {
		if valid[id] && !seen[id] {
			count++
			seen[id] = true
		}
	}
	if count < area.UnlockCount {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: area.UnlockItemID, ItemNum: 1}}, func(copy *Player) proto.StatusCode { copy.NebulaPage(page).IsReward = true; return 1 })
}
func (s *Player) ClaimNebulaTasks(ids []uint32) ([]uint32, []*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	c := gdconf.GetPreservedWorld()
	if c == nil {
		return nil, nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if len(ids) == 0 || len(ids) > 1000 {
		return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	claimed := s.NebulaState().AbilityBadgeRewardAchieveIds
	requested := map[uint32]bool{}
	for _, id := range ids {
		requested[id] = true
	}
	selected := []uint32{}
	rewards := []gdconf.ActivityReward{}
	seen := map[uint32]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if slices.Contains(claimed, id) {
			continue
		}
		if !s.nebulaComplete(id) {
			return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		found := false
		for _, area := range c.Areas {
			for _, task := range c.Tasks[area.RewardQuestID].StoneRewardQuestDataGroupInfo {
				if task.AchieveConditionID != id {
					continue
				}
				if task.ShowAchieveConditionID != 0 && !slices.Contains(claimed, task.ShowAchieveConditionID) && !(requested[task.ShowAchieveConditionID] && s.nebulaComplete(task.ShowAchieveConditionID)) {
					return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
				}
				rewards = append(rewards, gdconf.ActivityReward{ItemID: area.ItemID, ItemNum: 1})
				found = true
			}
		}
		if !found {
			return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		selected = append(selected, id)
	}
	if len(selected) == 0 {
		return nil, nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
	}
	items, changed, status := s.ActivityTransaction(nil, rewards, func(copy *Player) proto.StatusCode {
		n := copy.NebulaState()
		n.AbilityBadgeRewardAchieveIds = unionIDs(n.AbilityBadgeRewardAchieveIds, selected)
		return 1
	})
	return selected, items, changed, status
}
