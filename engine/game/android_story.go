package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Android acknowledges the non-tracked cutscene as well as the objective.
// Only a visible companion of the current main-story objective in this scene
// can be acknowledged without a progression event. Never grant progress here.
func androidStoryCue(p *model.Player, scene, resource uint32) bool {
	if scene == 0 || resource == 0 {
		return false
	}
	for _, id := range activeOrdinaryQuests(p) {
		q := gdconf.GetQuestInfos()[id]
		if q == nil || q.Config == nil || q.Config.NewType != 1 || q.ConditionSetGroup == nil {
			continue
		}
		rules, ok := questRules(q)
		if !ok {
			continue
		}
		for _, set := range q.ConditionSetGroup.QuestConditionSet {
			for i, cid := range set.AchieveConditionID {
				rule := rules[uint32(cid)]
				if rule == nil || i >= len(set.ResourceID) {
					continue
				}
				// A tracked NPC (37) and a tracked scene event (40) have
				// different target types. A separate introductory scene is
				// never the NPC dialogue, objective or its completion event.
				var targetKind int32
				switch rule.NewAchieveCondition {
				case 37:
					if len(rule.Param) != 2 || rule.Param[1] <= 0 || uint32(rule.Param[1]) == resource {
						continue
					}
					targetKind = 0
				case 40:
					if len(rule.Param) != 1 {
						continue
					}
					targetKind = 2
				default:
					continue
				}
				if rule.Param[0] <= 0 || uint32(rule.Param[0]) == resource {
					continue
				}
				cfg := gdconf.GetQuestResource(uint32(set.ResourceID[i]))
				if cfg == nil {
					continue
				}
				var target, cue bool
				for _, row := range cfg.QuestResourceItems {
					if row == nil || uint32(row.SceneID) != scene {
						continue
					}
					if row.NewQuestResourceType == targetKind && row.QuestResourceID == rule.Param[0] && row.IsTrack {
						target = true
					}
					if row.NewQuestResourceType == 2 && uint32(row.QuestResourceID) == resource && !row.IsTrack && row.IsShow_QuestStatus1 {
						cue = true
					}
				}
				if target && cue {
					return true
				}
			}
		}
	}
	return false
}

// The Android chapter panel sends Story.ID for a main-story acceptance.
// A story points to its first quest through Story.QuestID. Preserve the
// original step-based path, prerequisite checks, reward IDs and receipts.
func androidFirstQuest(r *proto.AcceptQuestReq) *proto.AcceptQuestReq {
	if r == nil || r.QuestType != proto.EQuestType_EQuestType_MainQuest || gdconf.GetQuestInfos()[r.QuestId] != nil {
		return r
	}
	for _, chapter := range gdconf.GetStoryChapters() {
		if chapter == nil {
			continue
		}
		story := chapter.StoryList[r.QuestId]
		if story == nil || story.QuestID <= 0 {
			continue
		}
		id := uint32(story.QuestID)
		steps := gdconf.GetQuestChain(id)
		if len(steps) == 0 || steps[0] == nil || steps[0].Config == nil {
			return r
		}
		first := steps[0].Config
		if first.NewType == int32(r.QuestType) && uint32(first.QuestGroup) == id && uint32(first.ID) == id {
			return &proto.AcceptQuestReq{QuestId: id, QuestType: r.QuestType}
		}
	}
	return r
}
