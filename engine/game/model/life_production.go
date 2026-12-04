package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
)

func ProductionFashion(itemID uint32) *ItemFashionInfo {
	conf := gdconf.GetFashionAllInfo(itemID)
	if conf == nil {
		return nil
	}
	return newItemFashionInfo(conf)
}
func (s *Player) SaveLifeInfo(life *proto.GetLifeInfoRsp) {
	if life == nil || life.LifeBaseInfo == nil {
		return
	}
	if s.Progress == nil {
		s.Progress = &CapturedProgress{}
	}
	if s.Progress.Life == nil {
		s.Progress.Life = map[uint32]*proto.GetLifeInfoRsp{}
	}
	s.Progress.Life[uint32(life.LifeBaseInfo.LifeType)] = life
}
func lifeRecord(life *proto.GetLifeInfoRsp, id uint32) *proto.Achieve {
	if life.LifeAchieve == nil {
		life.LifeAchieve = &proto.LifeAchieve{LifeType: life.LifeBaseInfo.LifeType}
	}
	for _, record := range life.LifeAchieve.LifeAchieve_ {
		if record.AchieveId == id {
			return record
		}
	}
	record := &proto.Achieve{AchieveId: id}
	life.LifeAchieve.LifeAchieve_ = append(life.LifeAchieve.LifeAchieve_, record)
	return record
}
func (s *Player) RecordProduction(kind proto.LifeType, r *gdconf.LifeRecipe, result *proto.LifeCommonResult) {
	life := s.GetLifeInfo(kind)
	cfg := gdconf.GetLifeConfig(kind)
	if cfg == nil || life.LifeBaseInfo == nil {
		return
	}
	amount := uint64(0)
	if result.IsSuccess {
		amount = 1
		for _, item := range result.ResultItems {
			if n := item.GetMainItem().GetBaseItem().GetNum(); n > 1 {
				amount = uint64(n)
			}
		}
	}
	if amount > 0 {
		for _, reward := range r.Rewards() {
			record := lifeRecord(life, reward.AchieveConditionID)
			if record.Count <= math.MaxUint64-amount {
				record.Count += amount
			} else {
				record.Count = math.MaxUint64
			}
		}
	}
	conditions := map[proto.LifeType][2]int32{1: {22, 23}, 3: {47, 50}, 4: {46, 49}, 5: {48, 51}}
	condition := conditions[kind][0]
	if kind == 1 && !result.IsSuccess {
		condition = 23
	} else if kind != 1 && r.Process() {
		condition = conditions[kind][1]
	}
	if kind != 1 && !result.IsSuccess {
		condition = -1
	}
	if level := cfg.Levels[life.LifeBaseInfo.Level]; level != nil {
		for _, rule := range level.Rules() {
			ach := gdconf.GetAchieveConfigure(rule.AchieveConditionID)
			matches := ach != nil && ach.NewAchieveCondition == condition && len(ach.Param) == 0
			targetCondition := map[proto.LifeType]int32{1: 20, 3: 56, 4: 55, 5: 57}[kind]
			if ach != nil && result.IsSuccess && ach.NewAchieveCondition == targetCondition && len(ach.Param) == 1 && uint32(ach.Param[0]) == r.ID {
				matches = true
			}
			if !matches {
				continue
			}
			record := lifeRecord(life, rule.AchieveConditionID)
			before := record.Count
			if record.Count < math.MaxUint64 {
				record.Count++
			}
			if before < rule.CompleteLimit && life.LifeBaseInfo.ProficiencyValue < level.UpgradeLevelByProficiency {
				remaining := level.UpgradeLevelByProficiency - life.LifeBaseInfo.ProficiencyValue
				life.LifeBaseInfo.ProficiencyValue += min(rule.Proficiency, remaining)
			}
		}
	}
	s.SaveLifeInfo(life)
	if condition >= 0 {
		s.RecordActivityEvent(condition, r.ID, 1)
	}
	if result.IsSuccess {
		s.RecordActivityEvent(map[proto.LifeType]int32{1: 20, 3: 56, 4: 55, 5: 57}[kind], r.ID, 1)
	}
}

// Skill-level quests observe actual learned levels, including completion of a
// local timer, rather than synthesizing recipe or production history.
func (s *Player) RecordSkillProgress(kind proto.LifeType) {
	life := s.GetLifeInfo(kind)
	cfg := gdconf.GetLifeConfig(kind)
	if cfg == nil || life.LifeBaseInfo == nil {
		return
	}
	level := cfg.Levels[life.LifeBaseInfo.Level]
	if level == nil {
		return
	}
	var total uint64
	for _, skill := range life.GetLifeSkill().GetLifeSkillInfo() {
		total += uint64(skill.Lv)
	}
	condition := map[proto.LifeType]int32{1: 24, 2: 29, 3: 53, 4: 52, 5: 54}[kind]
	if condition == 0 {
		return
	}
	for _, rule := range level.Rules() {
		ach := gdconf.GetAchieveConfigure(rule.AchieveConditionID)
		if ach == nil || ach.NewAchieveCondition != condition || len(ach.Param) != 0 {
			continue
		}
		record := lifeRecord(life, rule.AchieveConditionID)
		before := min(record.Count, rule.CompleteLimit)
		record.Count = max(record.Count, total)
		after := min(record.Count, rule.CompleteLimit)
		if after > before && life.LifeBaseInfo.ProficiencyValue < level.UpgradeLevelByProficiency {
			remaining := uint64(level.UpgradeLevelByProficiency - life.LifeBaseInfo.ProficiencyValue)
			gain := min((after-before)*uint64(rule.Proficiency), remaining)
			life.LifeBaseInfo.ProficiencyValue += uint32(gain)
		}
	}
	s.SaveLifeInfo(life)
}
