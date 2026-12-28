package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

// Entrance availability is independent of FullAccess and of completion state.
// A recorded personal entrance, a real area unlock, or an active explicitly
// bound ordinary quest can expose it; unrelated quests are never fabricated.
func (s *Player) AvailableFlagIDs(scene uint32) []uint32 {
	return s.AvailableFlagIDsAt(scene, time.Now())
}

func (s *Player) AvailableFlagIDsAt(scene uint32, now time.Time) []uint32 {
	available := map[uint32]bool{}
	var local *SceneInfo
	if s.Scene != nil {
		local = s.Scene.SceneMap[scene]
	}
	if local != nil && local.Captured != nil {
		for _, id := range local.Captured.FlagIds {
			available[id] = true
		}
	}
	c := gdconf.GetMapEvents()
	if c != nil && local != nil {
		if unlocked, _ := s.KnownAreaUnlockCount(scene); unlocked > 0 {
			for _, id := range c.ExplorationFlags[scene] {
				available[id] = true
			}
		}
		for id, area := range local.AreaDatas {
			if area != nil && area.AreaState == proto.AreaState_AreaState_Unlock && c.Areas[scene][id] {
				for _, flag := range c.AreaFlags[id] {
					available[flag] = true
				}
			}
		}
		if local.Captured != nil {
			for _, area := range local.Captured.Areas {
				if area != nil && area.AreaState == proto.AreaState_AreaState_Unlock && c.Areas[scene][area.AreaId] {
					for _, flag := range c.AreaFlags[area.AreaId] {
						available[flag] = true
					}
				}
			}
		}
	}
	for _, q := range s.GetQuestDetailAt(now).Quests {
		if !ordinaryQuest(q) || q.Status != proto.QuestStatus_QuestStatus_InProgress || s.QuestSourceAmbiguous(q.QuestId) {
			continue
		}
		cfg := gdconf.GetQuestInfos()[q.QuestId]
		if cfg.ConditionSetGroup == nil {
			continue
		}
		for _, set := range cfg.ConditionSetGroup.QuestConditionSet {
			for index, cid := range set.AchieveConditionID {
				if index >= len(set.ResourceID) {
					continue
				}
				rid := set.ResourceID[index]
				state := int32(0)
				for _, condition := range q.Conditions {
					if condition != nil && condition.ConditionId == uint32(cid) {
						state = int32(condition.Status)
					}
				}
				if r := gdconf.GetQuestResource(uint32(rid)); r != nil {
					for _, item := range r.QuestResourceItems {
						visible := map[int32]bool{0: item.IsShow_QuestStatus0, 1: item.IsShow_QuestStatus1, 2: item.IsShow_QuestStatus2, 3: item.IsShow_QuestStatus3}[state]
						if visible && item.NewQuestResourceType == 1 && uint32(item.SceneID) == scene {
							available[uint32(item.QuestResourceID)] = true
						}
					}
				}
			}
		}
	}
	var out []uint32
	questBound, questVisible := s.questFlagVisibilityByTypeAt(scene, true, now)
	if c != nil {
		for id, visible := range questVisible {
			flag := gdconf.GetFlagConfigure(id)
			if !visible || !c.QuestMapFlags[id] || flag == nil || uint32(flag.SceneID) != scene {
				continue
			}
			for _, part := range flag.FlagGroupInfo {
				if part.IsItemUnlock && (part.NewMissionType == 1 || part.NewMissionType == 5 || part.NewMissionType == 7) {
					available[id] = true
					break
				}
			}
		}
	}
	scheduled, scheduleScope := s.mapDailyFlagAllowlistAt(scene, now)
	for _, flag := range gdconf.GetSceneFlagConfigure(scene) {
		// Existing successful personal history proves that this entrance was known.
		if local != nil && local.Captured != nil {
			for _, old := range local.Captured.Flags {
				for _, part := range flag.FlagGroupInfo {
					if old.BattleId == uint32(part.RelationID) && old.Type == proto.EMissionType(part.NewMissionType) && (old.State == 1 || old.FinishTimes > 0) {
						available[uint32(flag.ID)] = true
					}
				}
			}
		}
		id := uint32(flag.ID)
		if available[id] && (!questBound[id] || questVisible[id]) && (!scheduleScope || !scheduledMapMission(id) || scheduled[id]) {
			out = append(out, uint32(flag.ID))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// A recorded entrance is not permission to replay a finished story. Apply only
// explicit same-scene Flag resources of known ordinary quest rows. Unknown
// resources/names do not create a relationship, and historical progress is never
// removed. A shared entrance remains usable if a real active bound row shows it.
func (s *Player) questFlagVisibility(scene uint32) (map[uint32]bool, map[uint32]bool) {
	return s.questFlagVisibilityByType(scene, true)
}

func (s *Player) questFlagVisibilityByType(scene uint32, includeSide bool) (map[uint32]bool, map[uint32]bool) {
	return s.questFlagVisibilityByTypeAt(scene, includeSide, time.Now())
}

func (s *Player) questFlagVisibilityByTypeAt(scene uint32, includeSide bool, now time.Time) (map[uint32]bool, map[uint32]bool) {
	bound, visible := map[uint32]bool{}, map[uint32]bool{}
	for _, q := range s.GetQuestDetailAt(now).Quests {
		if !ordinaryQuest(q) || s.QuestSourceAmbiguous(q.QuestId) {
			continue
		}
		cfg := gdconf.GetQuestInfos()[q.QuestId]
		if !includeSide && cfg.Config.NewType == 2 {
			continue
		}
		if cfg.ConditionSetGroup == nil {
			continue
		}
		for _, set := range cfg.ConditionSetGroup.QuestConditionSet {
			for index, cid := range set.AchieveConditionID {
				if index >= len(set.ResourceID) {
					continue
				}
				resource := gdconf.GetQuestResource(uint32(set.ResourceID[index]))
				if resource == nil {
					continue
				}
				state := q.Status
				for _, condition := range q.Conditions {
					if condition != nil && condition.ConditionId == uint32(cid) && q.Status != proto.QuestStatus_QuestStatus_Finish {
						state = condition.Status
					}
				}
				for _, item := range resource.QuestResourceItems {
					if item.NewQuestResourceType != 1 || uint32(item.SceneID) != scene || item.QuestResourceID <= 0 {
						continue
					}
					id := uint32(item.QuestResourceID)
					bound[id] = true
					show := map[proto.QuestStatus]bool{0: item.IsShow_QuestStatus0, 1: item.IsShow_QuestStatus1, 2: item.IsShow_QuestStatus2, 3: item.IsShow_QuestStatus3}[state]
					visible[id] = visible[id] || show
				}
			}
		}
	}
	return bound, visible
}

func (s *Player) FlagAvailable(scene, flag uint32) bool {
	return slices.Contains(s.AvailableFlagIDs(scene), flag)
}

func (s *Player) KnownAreaUnlockCount(scene uint32) (uint32, bool) {
	c := gdconf.GetMapEvents()
	if c == nil || c.Areas[scene] == nil || s.Scene == nil {
		return 0, false
	}
	local := s.Scene.SceneMap[scene]
	if local == nil {
		return 0, false
	}
	ids := map[uint32]bool{}
	for id, area := range local.AreaDatas {
		if area != nil && area.AreaState == proto.AreaState_AreaState_Unlock && c.Areas[scene][id] {
			ids[id] = true
		}
	}
	if local.Captured != nil {
		for _, area := range local.Captured.Areas {
			if area != nil && area.AreaState == proto.AreaState_AreaState_Unlock && c.Areas[scene][area.AreaId] {
				ids[area.AreaId] = true
			}
		}
	}
	return uint32(len(ids)), true
}

// SwapVisibleFlags tracks the last view sent to this scene, never the save.
func (p *ScenePlayerInfo) SwapVisibleFlags(scene uint32, ids []uint32) []uint32 {
	p.flagMu.Lock()
	defer p.flagMu.Unlock()
	var before []uint32
	if p.flagScene == scene {
		before = p.visibleFlags
	}
	p.flagScene = scene
	p.visibleFlags = slices.Clone(ids)
	return before
}
