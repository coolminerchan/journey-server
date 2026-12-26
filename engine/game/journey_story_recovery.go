package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Chapter 1, story 7 ("芳汀的帮助") and prologue story 7 ("水车上的风景")
// both use a one-shot flag as step four. Their marker, mission and condition
// identifiers are different. Never use an entrance ID as a victory receipt.
type journeyStoryFlag struct {
	quest, condition, marker, mission uint32
	kind                              proto.EMissionType
}

var journeyStoryFlags = [...]journeyStoryFlag{
	{101074, 11010741, 11031, 110310, 0},
	{100074, 11000741, 10002, 1002, 1},
}

func (f journeyStoryFlag) matchesConfig(cfg *gdconf.QuestInfo) bool {
	rules, ok := questRules(cfg)
	if !ok || cfg.Config.NewType != 1 || !cfg.Config.IsImmedReward ||
		cfg.Config.Reward != 0 || cfg.Config.FirstReward != 0 ||
		uint32(cfg.Config.QuestGroup) != f.quest-3 || len(rules) != 1 {
		return false
	}
	rule := rules[f.condition]
	if rule == nil || rule.NewAchieveCondition != 4 || rule.CountParam != 1 ||
		len(rule.Param) != 1 || uint32(rule.Param[0]) != f.mission ||
		!questSceneMatches(cfg, f.condition, 1, f.marker, 1) {
		return false
	}
	flag := gdconf.GetFlagConfigure(f.marker)
	if flag == nil || flag.SceneID != 1 {
		return false
	}
	for _, part := range flag.FlagGroupInfo {
		if part != nil && part.IsItemUnlock && uint32(part.RelationID) == f.mission &&
			proto.EMissionType(part.NewMissionType) == f.kind {
			return true
		}
	}
	return false
}

func (f journeyStoryFlag) completed(s *model.Player) bool {
	if s.Scene == nil {
		return false
	}
	scene := s.Scene.SceneMap[1]
	if scene == nil {
		return false
	}
	for _, v := range scene.Captured.GetFlags() {
		if v != nil && v.BattleId == f.mission && v.Type == f.kind &&
			(v.State == proto.BattleState_BattleState_Finish || v.FinishTimes > 0) {
			return true
		}
	}
	return false
}

// Only repair an accepted, unclaimed, single-step objective with no item
// payout. Neither a visible marker nor a failed or abandoned run qualifies.
// Reuse settlement and activation so later dialogue, chapter requirements,
// and story-level reward claims stay under the existing rules.
func (f journeyStoryFlag) repair(s *model.Player, changed map[uint32]bool) proto.StatusCode {
	q := s.QuestRecord(f.quest)
	if q == nil || (q.Status != 1 && q.Status != 2) || q.BonusTimes != 0 || q.CompleteCount > 1 ||
		s.QuestSourceAmbiguous(f.quest) || s.QuestClaimed(questStepKey(f.quest)) ||
		s.QuestClaimed(questFirstKey(f.quest)) || !questFinished(s, f.quest-1) ||
		s.QuestRecord(f.quest+1).GetStatus() >= 1 {
		return 1
	}
	cfg := gdconf.GetQuestInfos()[f.quest]
	if !f.matchesConfig(cfg) {
		return 1
	}
	var condition *proto.Condition
	for _, row := range q.Conditions {
		if row != nil && row.ConditionId == f.condition {
			if condition != nil {
				return 1
			}
			condition = row
		}
	}
	normalized := false
	if condition == nil {
		if q.Status != 1 {
			return 1
		}
		condition = &proto.Condition{ConditionId: f.condition, Status: 1}
		q.Conditions = append(q.Conditions, condition)
		normalized = true
	}
	if condition.Status == 0 && q.Status == 1 && condition.Progress == 0 {
		condition.Status = 1
		normalized = true
	}
	ok := condition.Progress == 1 && condition.Status == proto.QuestStatus_QuestStatus_Completed
	if !ok && !f.completed(s) {
		if !normalized {
			return 1
		}
	} else {
		condition.Progress = 1
		condition.Status = proto.QuestStatus_QuestStatus_Completed
		q.CompleteCount = 1
		q.Status = proto.QuestStatus_QuestStatus_Completed
	}
	if !s.SetQuestRecord(q) {
		return proto.StatusCode_StatusCode_SysErr
	}
	changed[f.quest] = true
	if q.Status != proto.QuestStatus_QuestStatus_Completed {
		return 1
	}
	_, _, status := payQuestStep(s, cfg)
	if status != 1 {
		return status
	}
	activateNextQuest(s, uint32(cfg.Config.QuestGroup), changed)
	return 1
}

// Called before serializing PlayerMainDataRsp. The atomic snapshot ensures
// that subsequent logins see the same step and never repeat settlement.
func journeyRecoverStoryLogin(s *model.Player) proto.StatusCode {
	for _, f := range journeyStoryFlags {
		if status := s.QuestRecord(f.quest).GetStatus(); status == 1 || status == 2 {
			_, _, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
				for _, target := range journeyStoryFlags {
					if code := target.repair(p, map[uint32]bool{}); code != 1 {
						return nil, nil, code
					}
				}
				return nil, nil, 1
			})
			return status
		}
	}
	return 1
}
