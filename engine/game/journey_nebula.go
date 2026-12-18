package game

import (
	"slices"
	"sort"

	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// On Android the initial board looks up each page, even in a profile with
// no active boxes. Complete the response, never the player's saved history.
func journeyBadgeList(s *model.Player) *proto.AbilityBadgeListRsp {
	view := s.NebulaView()
	catalog := gdconf.GetPreservedWorld()
	if catalog == nil {
		return view
	}
	pages := map[uint32]bool{}
	for _, row := range view.AbilityBadgePages {
		pages[row.GetPage()] = true
	}
	known := map[uint32]*proto.Achieve{}
	for _, row := range view.AbilityBadgeAchieves {
		if row != nil {
			known[row.AchieveId] = row
		}
	}
	for id, area := range catalog.Areas {
		if !pages[id] {
			view.AbilityBadgePages = append(view.AbilityBadgePages, &proto.AbilityBadgePageInfo{Page: id})
		}
		for _, box := range catalog.Boards[area.UnlockID].StoneUnlockDataGroupInfo {
			for _, condition := range box.UnlockAchieveID {
				cfg := gdconf.GetAchieveConfigure(condition)
				if cfg == nil || cfg.NewAchieveCondition != int32(proto.EAchieveCondition_EAchieveCondition_ItemNum) {
					continue
				}
				row := known[condition]
				if row == nil {
					row = &proto.Achieve{AchieveId: condition}
					known[condition] = row
					view.AbilityBadgeAchieves = append(view.AbilityBadgeAchieves, row)
				}
				for _, itemID := range cfg.Param {
					if s.Item != nil && itemID > 0 {
						if item := s.Item.ItemBaseInfo[uint32(itemID)]; item != nil && item.Num > 0 {
							row.Count = max(row.Count, uint64(item.Num))
						}
					}
				}
			}
		}
	}
	sort.SliceStable(view.AbilityBadgePages, func(i, j int) bool { return view.AbilityBadgePages[i].GetPage() < view.AbilityBadgePages[j].GetPage() })
	sort.SliceStable(view.AbilityBadgeAchieves, func(i, j int) bool {
		return view.AbilityBadgeAchieves[i].GetAchieveId() < view.AbilityBadgeAchieves[j].GetAchieveId()
	})
	return view
}

// These four function nodes are identified by the actual board, box and
// localized StoneUnlockData icon. The request itself never specifies a reward.
func journeyBadgeFunction(page, box uint32) uint32 {
	catalog := gdconf.GetPreservedWorld()
	if catalog == nil {
		return 0
	}
	area, ok := catalog.Areas[page]
	if !ok {
		return 0
	}
	for _, node := range catalog.Boards[area.UnlockID].StoneUnlockDataGroupInfo {
		if node.BoxID != box || node.ItemID != area.ItemID {
			continue
		}
		switch [3]uint32{page, box, node.IconID} {
		case [3]uint32{1, 31, 100411}:
			return 101000000 // 二段跳
		case [3]uint32{1, 32, 100412}:
			return 101000005 // 开伞·花园
		case [3]uint32{1, 33, 100413}:
			return 100000023 // 间隙
		case [3]uint32{2, 31, 200411}:
			return 101000004 // 奔跑
		}
	}
	return 0
}

// Called on the unpublished copy inside QuestRewardSnapshot. Any failure
// rolls back the cost, active box, unlock item and main-story transition.
func journeyActivateBadge(p *model.Player, page, box, scene uint32, quests map[uint32]bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	id := journeyBadgeFunction(page, box)
	if id != 0 {
		cfg := gdconf.GetPlayerUnlockConfigure(int32(id))
		if cfg == nil || uint32(cfg.ItemID) != id {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		area := gdconf.GetPreservedWorld().Areas[page]
		if area.UnlockItemID != 0 && !slices.Contains(p.GetUnlockFunctions(), area.UnlockItemID) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
	}
	items, notice, status := p.ActivateNebula(page, box)
	if status != 1 || id == 0 {
		return items, notice, status
	}
	// GetUnlockFunctions includes all visible entries in full-access mode.
	// Visibility cannot serve as an inventory receipt in either mode.
	if !journeyOwnsFunction(p, id) {
		a, b, code := p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: id, ItemNum: 1}}, nil)
		if code != 1 {
			return nil, nil, code
		}
		items = append(items, a...)
		notice = append(notice, b...)
	}
	_, delta, code := refreshQuestFacts(p, scene, quests)
	if code != 1 {
		return nil, nil, code
	}
	return items, append(notice, delta...), 1
}

func journeyOwnsFunction(p *model.Player, id uint32) bool {
	if p.Item == nil {
		return false
	}
	item := p.Item.ItemBaseInfo[id]
	return item != nil && item.Num > 0
}

// An older engine could consume the first star and mark the box but leave
// the accepted double-jump step waiting for its function item. Reconcile
// only that exact history. Do not infer progress from visibility, map
// completion, general unlocks, or a retained achievement threshold.
func journeyNeedsJumpReceipt(p *model.Player) bool {
	if p.Progress == nil || p.Progress.World == nil || p.Progress.World.Nebula == nil ||
		!journeyOwnsFunction(p, 100000008) || journeyOwnsFunction(p, 101000000) ||
		p.QuestRecord(100032).GetStatus() != 1 || journeyBadgeFunction(1, 31) != 101000000 {
		return false
	}
	for _, row := range p.Progress.World.Nebula.AbilityBadgePages {
		if row.GetPage() == 1 && slices.Contains(row.GetActiveBoxIds(), uint32(31)) {
			return true
		}
	}
	return false
}
func journeyRestoreJumpReceipt(s *model.Player) proto.StatusCode {
	if !journeyNeedsJumpReceipt(s) {
		return 1
	}
	_, _, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if !journeyNeedsJumpReceipt(p) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		return p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: 101000000, ItemNum: 1}}, nil)
	})
	return status
}
