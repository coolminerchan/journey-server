package game

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

// Local settlement contract: the configured Reward and, once, FirstReward are
// resolved separately. IsImmedReward settles on a new legal completion. Story
// and Extra claims have distinct namespaces. This is not a claim that the
// original service's undocumented timing or random distribution was measured.
type questEvent struct {
	Kind      int32
	Param     uint32
	Condition uint32
	Amount    uint32
	Scene     uint32
	Key       string
	Absolute  bool
}

func questKind(kind int32) bool      { return kind == 1 || kind == 2 || kind == 8 || kind == 9 }
func questStepKey(id uint32) string  { return fmt.Sprintf("step:%d", id) }
func questFirstKey(id uint32) string { return fmt.Sprintf("first:%d", id) }
func questStoryKey(id uint32) string { return fmt.Sprintf("story:%d", id) }
func questExtraKey(id uint32) string { return fmt.Sprintf("extra:%d", id) }

func questRules(cfg *gdconf.QuestInfo) (map[uint32]*excel.AchieveConfigure, bool) {
	if cfg == nil || cfg.Config == nil || !questKind(cfg.Config.NewType) || cfg.Config.LimitNum != 1 || cfg.ConditionSetGroup == nil || len(cfg.ConditionSetGroup.QuestConditionSet) == 0 {
		return nil, false
	}
	if cfg.Config.NewType == 8 && (cfg.Config.Reward <= 0 || len(gdconf.GetDelegateQuestOffers(uint32(cfg.Config.ID))) == 0) {
		return nil, false
	}
	out := map[uint32]*excel.AchieveConfigure{}
	for _, set := range cfg.ConditionSetGroup.QuestConditionSet {
		if set == nil || len(set.AchieveConditionID) == 0 || len(set.AchieveConditionID) > 128 {
			return nil, false
		}
		for _, id := range set.AchieveConditionID {
			rule := gdconf.GetAchieveConfigure(uint32(id))
			if rule == nil || rule.CountParam <= 0 || rule.CountParam > 1000000 {
				return nil, false
			}
			if cfg.Config.NewType == 8 {
				if len(rule.Param) != 1 || rule.Param[0] <= 0 {
					return nil, false
				}
				switch rule.NewAchieveCondition {
				case 1, 20, 28, 57, 67, 70, 72:
					out[uint32(id)] = rule
					continue
				default:
					return nil, false
				}
			}
			switch rule.NewAchieveCondition {
			case 4, 6, 37, 39, 40, 43, 44, 45, 113, 168:
			case 38:
				if rule.CountParam != 1 {
					return nil, false
				} // only the observed target-one contract
			default:
				return nil, false
			}
			out[uint32(id)] = rule
		}
	}
	return out, len(out) > 0
}

func questConditions(cfg *gdconf.QuestInfo, old *proto.Quest) ([]*proto.Condition, bool) {
	rules, ok := questRules(cfg)
	if !ok {
		return nil, false
	}
	out := []*proto.Condition{}
	seen := map[uint32]bool{}
	if old != nil {
		for _, row := range old.Conditions {
			if row != nil {
				out = append(out, pb.Clone(row).(*proto.Condition))
				seen[row.ConditionId] = true
			}
		}
	}
	var ids []uint32
	for id := range rules {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		out = append(out, &proto.Condition{ConditionId: id, Status: proto.QuestStatus_QuestStatus_InProgress})
	}
	return out, true
}

// Within a set every configured condition must meet its target; between sets a
// completed alternative suffices. Unrelated/unknown rows cannot complete it.
func questObjectives(cfg *gdconf.QuestInfo, q *proto.Quest) bool {
	rows := map[uint32]*proto.Condition{}
	for _, row := range q.Conditions {
		if row != nil {
			rows[row.ConditionId] = row
		}
	}
	for _, set := range cfg.ConditionSetGroup.QuestConditionSet {
		complete := len(set.AchieveConditionID) > 0
		for _, id := range set.AchieveConditionID {
			rule := gdconf.GetAchieveConfigure(uint32(id))
			row := rows[uint32(id)]
			if rule == nil || row == nil || row.Progress < uint32(rule.CountParam) || row.Status < proto.QuestStatus_QuestStatus_Completed {
				complete = false
				break
			}
		}
		if complete {
			return true
		}
	}
	return false
}

func questFinished(s *model.Player, id uint32) bool {
	// A local daily projection must not revoke an original Side prerequisite.
	if old := s.BaseQuestRecord(id); old != nil && old.Status == 3 {
		return true
	}
	q := s.QuestRecord(id)
	return q != nil && q.Status == proto.QuestStatus_QuestStatus_Finish
}
func questChainFinished(s *model.Player, group uint32) bool {
	chain := gdconf.GetQuestChain(group)
	if len(chain) == 0 {
		return false
	}
	for _, cfg := range chain {
		if !questFinished(s, uint32(cfg.Config.ID)) {
			return false
		}
	}
	return true
}
func storyForQuest(group uint32) (uint32, *excel.StoryConfigure) {
	for chapterID, chapter := range gdconf.GetStoryChapters() {
		for _, story := range chapter.StoryList {
			if uint32(story.QuestID) == group {
				return chapterID, story
			}
		}
	}
	return 0, nil
}
func sourceStoryClaimed(s *model.Player, chapterID, id uint32) bool {
	if s.Progress != nil && s.Progress.Quest != nil {
		for _, chapter := range s.Progress.Quest.Chapters {
			if chapter != nil && chapter.ChapterId == chapterID && slices.Contains(chapter.RewardedStoryIds, id) {
				return true
			}
		}
	}
	return false
}
func extraForQuest(group uint32) *excel.ExtraQuest {
	for _, chapter := range gdconf.GetStoryData().GetExtraChapter().GetDatas() {
		for _, row := range chapter.ExtraQuest {
			if uint32(row.QuestID) == group {
				return row
			}
		}
	}
	return nil
}
func questTimeOpen(value string) bool {
	if value == "" {
		return true
	}
	at, e := time.ParseInLocation("2006-01-02 15:04:05", value, time.FixedZone("Game", 8*3600))
	return e == nil && !time.Now().Before(at)
}

func questMapOpen(s *model.Player, requirement []int32) bool {
	if len(requirement) == 0 {
		return true
	}
	if len(requirement) != 2 || requirement[0] <= 0 || requirement[1] < 0 || requirement[1] > 100 {
		return false
	}
	value, known := s.SceneCompletion(uint32(requirement[0]))
	return known && value >= uint32(requirement[1])*100
}

func questChapterFinished(s *model.Player, id uint32) bool {
	ch := gdconf.GetStoryChapters()[id]
	if ch == nil || len(ch.StoryList) == 0 {
		return false
	}
	for sid, story := range ch.StoryList {
		if !sourceStoryClaimed(s, id, sid) && !s.QuestClaimed(questStoryKey(sid)) && !questChainFinished(s, uint32(story.QuestID)) {
			return false
		}
	}
	return true
}

func questAcceptable(s *model.Player, cfg *gdconf.QuestInfo, kind proto.EQuestType) proto.StatusCode {
	if cfg == nil || cfg.Config == nil || int32(kind) != cfg.Config.NewType {
		return proto.StatusCode_StatusCode_BadReq
	}
	if _, ok := questRules(cfg); !ok {
		return proto.StatusCode_StatusCode_ModuleClose
	}
	id, group := uint32(cfg.Config.ID), uint32(cfg.Config.QuestGroup)
	if s.QuestSourceAmbiguous(id) {
		return proto.StatusCode_StatusCode_ModuleClose
	}
	if _, daily := gdconf.GetMapDailyDefinitions()[id]; daily && !s.IsMapDailyQuest(id) {
		return proto.StatusCode_StatusCode_BadReq
	}
	if old := s.QuestRecord(id); old != nil && old.Status >= proto.QuestStatus_QuestStatus_InProgress {
		return 1
	}
	chain := gdconf.GetQuestChain(group)
	found := false
	for _, previous := range chain {
		if uint32(previous.Config.ID) == id {
			found = true
			break
		}
		if !questFinished(s, uint32(previous.Config.ID)) {
			return proto.StatusCode_StatusCode_BadReq
		}
	}
	if !found {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	level := progressLevel(s)
	switch cfg.Config.NewType {
	case 8:
		if !delegateQuestAvailable(s, id, time.Now()) {
			return proto.StatusCode_StatusCode_BadReq
		}
	case 1:
		chapterID, story := storyForQuest(group)
		if story == nil || level < uint32(story.LvUnlock) || !questTimeOpen(story.TimeUnlock) {
			return proto.StatusCode_StatusCode_BadReq
		}
		chapter := gdconf.GetStoryChapters()[chapterID]
		if chapter == nil || chapter.Config == nil || level < uint32(chapter.Config.LvUnlock) || !questTimeOpen(chapter.Config.TimeUnlock) || !questMapOpen(s, chapter.Config.MapCompletionUnlock) || !questMapOpen(s, story.MapCompletionUnlock) {
			return proto.StatusCode_StatusCode_BadReq
		}
		if chapter.Config.PreChapterUnlock > 0 && !questChapterFinished(s, uint32(chapter.Config.PreChapterUnlock)) {
			return proto.StatusCode_StatusCode_BadReq
		}
		if story.PreStoryUnlock != 0 {
			valid := false
			for cid, ch := range gdconf.GetStoryChapters() {
				if before := ch.StoryList[uint32(story.PreStoryUnlock)]; before != nil {
					valid = sourceStoryClaimed(s, cid, uint32(before.ID)) || s.QuestClaimed(questStoryKey(uint32(before.ID))) || questChainFinished(s, uint32(before.QuestID))
				}
			}
			if !valid {
				return proto.StatusCode_StatusCode_BadReq
			}
		}
	case 9:
		extra := extraForQuest(group)
		if extra == nil || level < uint32(extra.LvUnlock) || !questTimeOpen(extra.TimeUnlock) || extra.QuestUnlock > 0 && !questFinished(s, uint32(extra.QuestUnlock)) {
			return proto.StatusCode_StatusCode_BadReq
		}
	}
	return 1
}

func initializeQuest(s *model.Player, cfg *gdconf.QuestInfo) (*proto.Quest, bool) {
	id := uint32(cfg.Config.ID)
	old := s.QuestRecord(id)
	if old != nil && old.Status >= proto.QuestStatus_QuestStatus_InProgress {
		return old, true
	}
	q := &proto.Quest{QuestId: id, Status: proto.QuestStatus_QuestStatus_InProgress}
	if old != nil {
		q = old
		if q.CompleteCount != 0 || q.BonusTimes != 0 {
			return nil, false
		}
		q.Status = proto.QuestStatus_QuestStatus_InProgress
	}
	var ok bool
	q.Conditions, ok = questConditions(cfg, q)
	if !ok {
		return nil, false
	}
	if !s.SetQuestRecord(q) {
		return nil, false
	}
	if !s.IsMapDailyQuest(id) {
		s.QuestState().AcceptedAt[id] = time.Now().UnixMilli()
	}
	return q, true
}

func questRewardPool(id, level uint32) ([]gdconf.ActivityReward, bool) {
	if id == 0 {
		return nil, true
	}
	pool := gdconf.GetRewardPool(id)
	if pool == nil || len(pool.RewardPoolGroup) == 0 {
		return nil, false
	}
	out := []gdconf.ActivityReward{}
	for _, part := range pool.RewardPoolGroup {
		rows := gdconf.GetRewardItemPool(uint32(part.RewardPoolGroupID))
		if rows == nil {
			return nil, false
		}
		matched := false
		for _, r := range rows.RewardItemPoolGroup {
			if r.MinLevelLimit < 0 || r.MaxLevelLimit < 0 || r.MaxLevelLimit > 0 && r.MaxLevelLimit < r.MinLevelLimit {
				return nil, false
			}
			// Local Quest-only convention. 0/0 is an unfiltered configured row.
			if (r.MinLevelLimit != 0 || r.MaxLevelLimit != 0) && (level < uint32(r.MinLevelLimit) || level > uint32(r.MaxLevelLimit)) {
				continue
			}
			if len(r.NeedItems) != 0 || r.ItemID <= 0 || r.ItemMinCount < 1 || r.ItemMaxCount < r.ItemMinCount || r.ItemMaxCount > 1000000 {
				return nil, false
			}
			n := int64(r.ItemMinCount)
			if r.ItemMaxCount > r.ItemMinCount {
				n += rand.Int64N(int64(r.ItemMaxCount-r.ItemMinCount) + 1)
			}
			out = append(out, gdconf.ActivityReward{ItemID: uint32(r.ItemID), ItemNum: n})
			matched = true
		}
		if !matched {
			return nil, false
		}
	}
	return out, len(out) > 0 && len(out) <= 1000
}

func payQuestStep(s *model.Player, cfg *gdconf.QuestInfo) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	id := uint32(cfg.Config.ID)
	if cfg.Config.NewType == 8 && s.QuestSourceAmbiguous(id) {
		return nil, nil, proto.StatusCode_StatusCode_ModuleClose
	}
	if s.IsMapDailyQuest(id) {
		return payMapDaily(s, cfg)
	}
	q := s.QuestRecord(id)
	if q == nil || q.Status != proto.QuestStatus_QuestStatus_Completed || !questObjectives(cfg, q) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if s.QuestClaimed(questStepKey(id)) || q.BonusTimes > 0 {
		return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
	}
	if s.QuestClaimed(questFirstKey(id)) {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	rewards, ok := questRewardPool(uint32(cfg.Config.Reward), progressLevel(s))
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	first, ok := questRewardPool(uint32(cfg.Config.FirstReward), progressLevel(s))
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	rewards = append(rewards, first...)
	return s.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
		current := p.QuestRecord(id)
		if current == nil || current.Status != 2 || current.BonusTimes > 0 || p.QuestClaimed(questStepKey(id)) {
			return proto.StatusCode_StatusCode_AlreadyGotReward
		}
		current.Status = 3
		current.BonusTimes++
		for _, row := range current.Conditions {
			if row != nil && row.Status == 2 {
				row.Status = 3
			}
		}
		if !p.SetQuestRecord(current) {
			return proto.StatusCode_StatusCode_SysErr
		}
		p.QuestState().Claims[questStepKey(id)] = true
		if cfg.Config.FirstReward != 0 {
			p.QuestState().Claims[questFirstKey(id)] = true
		}
		if cfg.Config.NewType == 8 {
			p.RecordActivityEvent(154, id, 1)
		}
		return 1
	})
}

func payMapDaily(s *model.Player, cfg *gdconf.QuestInfo) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	id := uint32(cfg.Config.ID)
	if s.MapDailyClaimed(id) {
		return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
	}
	row := s.QuestRecord(id)
	if row == nil || row.Status != 2 || !questObjectives(cfg, row) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	rewards, ok := questRewardPool(uint32(cfg.Config.Reward), progressLevel(s))
	if !ok || len(rewards) == 0 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	settleOriginal := s.MapDailyFirstKnownUnclaimed(id)
	firstAllowed := settleOriginal && cfg.Config.FirstReward != 0
	if firstAllowed {
		first, valid := questRewardPool(uint32(cfg.Config.FirstReward), progressLevel(s))
		if !valid {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		rewards = append(rewards, first...)
	}
	dayKey := model.MapDailyDayKey(time.Now())
	bonus := gdconf.HistoricalShopOpen(20100) && s.MapDailyAnniversaryEligible(id, dayKey)
	if bonus {
		rewards = append(rewards, gdconf.ActivityReward{ItemID: 134, ItemNum: 20}, gdconf.ActivityReward{ItemID: 6044, ItemNum: 2})
	}
	return s.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
		if model.MapDailyDayKey(time.Now()) != dayKey {
			return proto.StatusCode_StatusCode_BadReq
		}
		if bonus {
			if !p.MapDailyAnniversaryEligible(id, dayKey) || !gdconf.HistoricalShopOpen(20100) {
				return proto.StatusCode_StatusCode_BadReq
			}
			p.MapDailies.Days[dayKey].AnniversaryBonusQuestID = id
		}
		current := p.QuestRecord(id)
		if current == nil || current.Status != 2 || p.MapDailyClaimed(id) {
			return proto.StatusCode_StatusCode_AlreadyGotReward
		}
		current.Status = 3
		if current.BonusTimes < math.MaxUint32 {
			current.BonusTimes++
		}
		for _, condition := range current.Conditions {
			if condition != nil && condition.Status == 2 {
				condition.Status = 3
			}
		}
		if !p.SetQuestRecord(current) || !p.MarkMapDailyClaimed(id) {
			return proto.StatusCode_StatusCode_SysErr
		}
		if settleOriginal {
			if firstAllowed {
				p.QuestState().Claims[questFirstKey(id)] = true
			}
			// The original known-unclaimed one-time Side has now legitimately
			// settled too. Record its completion separately so future daily
			// projections cannot revoke a story prerequisite or pay First again.
			p.QuestState().Claims[questStepKey(id)] = true
			p.QuestState().Quests[id] = pb.Clone(current).(*proto.Quest)
		}
		return proto.StatusCode_StatusCode_Ok
	})
}

func activateNextQuest(s *model.Player, group uint32, changed map[uint32]bool) {
	for _, cfg := range gdconf.GetQuestChain(group) {
		id := uint32(cfg.Config.ID)
		old := s.QuestRecord(id)
		if old != nil && old.Status == 3 {
			continue
		}
		if old != nil && old.Status >= 1 {
			return
		}
		if questAcceptable(s, cfg, proto.EQuestType(cfg.Config.NewType)) == 1 {
			if _, ok := initializeQuest(s, cfg); ok {
				changed[id] = true
			}
		}
		return
	}
}

func questSceneMatches(cfg *gdconf.QuestInfo, condition, scene, resource uint32, resourceType int32) bool {
	for _, set := range cfg.ConditionSetGroup.QuestConditionSet {
		for index, cid := range set.AchieveConditionID {
			if uint32(cid) != condition || index >= len(set.ResourceID) {
				continue
			}
			id := set.ResourceID[index]
			if r := gdconf.GetQuestResource(uint32(id)); r != nil {
				for _, item := range r.QuestResourceItems {
					if uint32(item.SceneID) == scene && (resource == 0 || item.NewQuestResourceType == resourceType && uint32(item.QuestResourceID) == resource) {
						return true
					}
				}
			}
		}
	}
	return false
}

func eventMatches(cfg *gdconf.QuestInfo, id uint32, rule *excel.AchieveConfigure, event questEvent) bool {
	if rule.NewAchieveCondition != event.Kind || event.Amount == 0 {
		return false
	}
	if event.Condition != 0 && event.Condition != id {
		return false
	}
	if event.Kind == 37 {
		return questSceneMatches(cfg, id, event.Scene, 0, 0)
	}
	if event.Kind == 40 {
		return len(rule.Param) == 1 && uint32(rule.Param[0]) == event.Param && questSceneMatches(cfg, id, event.Scene, event.Param, 2)
	}
	if event.Kind == 4 {
		if len(rule.Param) != 1 || uint32(rule.Param[0]) != event.Param {
			return false
		}
		for _, flag := range gdconf.GetSceneFlagConfigure(event.Scene) {
			for _, part := range flag.FlagGroupInfo {
				if uint32(part.RelationID) == event.Param && questSceneMatches(cfg, id, event.Scene, uint32(flag.ID), 1) {
					return true
				}
			}
		}
		return false
	}
	if event.Kind == 38 || event.Kind == 168 {
		return len(rule.Param) == 0 || len(rule.Param) == 1 && uint32(rule.Param[0]) == event.Param
	}
	if event.Kind == 45 {
		return len(rule.Param) == 1 && uint32(rule.Param[0]) == event.Param && questSceneMatches(cfg, id, event.Scene, 0, 0)
	}
	if event.Kind == 6 {
		if len(rule.Param) != 1 {
			return false
		}
		id := uint32(rule.Param[0])
		if id == event.Param {
			return true
		}
		cfg := gdconf.GetDungeonConfigure(event.Param)
		return cfg != nil && (uint32(cfg.ID) == id || uint32(cfg.DungeonID) == id)
	}
	return len(rule.Param) > 0 && uint32(rule.Param[0]) == event.Param
}

func questDungeonCompletion(p *model.Player, run *model.DungeonRun, changed map[uint32]bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	key := fmt.Sprintf("dungeon/%d/%d", run.ID, run.Started)
	items, notice, status := applyQuestEvent(p, questEvent{Kind: 6, Param: run.ID, Scene: run.Parent, Amount: 1, Key: key}, changed)
	if status != 1 {
		return nil, nil, status
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	for _, flag := range gdconf.GetSceneFlagConfigure(run.Parent) {
		for _, part := range flag.FlagGroupInfo {
			if part.NewMissionType != 5 && part.NewMissionType != 7 {
				continue
			}
			relation := uint32(part.RelationID)
			if relation != run.ID && relation != uint32(cfg.ID) && relation != uint32(cfg.DungeonID) {
				continue
			}
			// Flag mission type and Dungeon.NewMissionType are distinct enums. Their
			// explicit RelationID/actual or logical dungeon ID is the binding.
			row := &proto.FlagBattleData{BattleId: relation, Type: proto.EMissionType(part.NewMissionType), State: 1, FinishTimes: 1}
			for _, old := range p.GetSceneModel().GetSceneInfo(run.Parent).Captured.GetFlags() {
				if old.BattleId == relation && old.Type == row.Type {
					row = pb.Clone(old).(*proto.FlagBattleData)
					row.State = 1
					if row.FinishTimes < math.MaxUint32 {
						row.FinishTimes++
					}
				}
			}
			p.MergeFlag(run.Parent, row)
			a, b, code := applyQuestEvent(p, questEvent{Kind: 4, Param: relation, Scene: run.Parent, Amount: 1, Key: key}, changed)
			if code != 1 {
				return nil, nil, code
			}
			items = append(items, a...)
			notice = append(notice, b...)
		}
	}
	return items, notice, 1
}

func activeOrdinaryQuests(s *model.Player) []uint32 {
	seen := map[uint32]bool{}
	var out []uint32
	for _, q := range s.GetQuestDetail().Quests {
		if q == nil || q.QuestId == 0 || q.ActivityId != 0 || q.Status != 1 || seen[q.QuestId] || s.QuestSourceAmbiguous(q.QuestId) {
			continue
		}
		if cfg := gdconf.GetQuestInfos()[q.QuestId]; cfg != nil && questKind(cfg.Config.NewType) {
			seen[q.QuestId] = true
			out = append(out, q.QuestId)
		}
	}
	slices.Sort(out)
	return out
}

// Current holdings and completion ratios are absolute facts. Reopening a page
// or moving through the same scene cannot add them a second time.
func refreshQuestFacts(s *model.Player, scene uint32, changed map[uint32]bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	// An imported save can already own the exact mission receipt as
	// the preceding dialogue activates this one-shot objective.
	for _, target := range journeyStoryFlags {
		if changed[target.quest] {
			if code := target.repair(s, changed); code != 1 {
				return nil, nil, code
			}
		}
	}
	var items, notice []*proto.ItemDetail
	for _, qid := range activeOrdinaryQuests(s) {
		cfg := gdconf.GetQuestInfos()[qid]
		rules, ok := questRules(cfg)
		if !ok {
			continue
		}
		for cid, rule := range rules {
			if len(rule.Param) != 1 || rule.Param[0] <= 0 {
				continue
			}
			param := uint32(rule.Param[0])
			var value uint32
			known := false
			switch rule.NewAchieveCondition {
			case 43:
				value, known = s.KnownAreaUnlockCount(param)
			case 39:
				value, known = 1, scene == param
			case 44:
				if s.Item != nil {
					if row := s.Item.ItemBaseInfo[param]; row != nil && row.Num >= 0 {
						value = uint32(min(int64(math.MaxUint32), row.Num))
						known = true
					}
				}
			case 113:
				value, known = s.SceneCompletion(param)
			default:
				continue
			}
			if !known || value == 0 {
				continue
			}
			a, b, status := applyQuestEvent(s, questEvent{Kind: rule.NewAchieveCondition, Param: param, Condition: cid, Amount: value, Absolute: true}, changed)
			if status != 1 {
				return nil, nil, status
			}
			items = append(items, a...)
			notice = append(notice, b...)
		}
	}
	return items, notice, 1
}

func applyQuestEvent(s *model.Player, event questEvent, changed map[uint32]bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	var granted, notice []*proto.ItemDetail
	// Snapshot the active set first: one event cannot advance a newly activated
	// next step just because it happens to have the same general condition kind.
	for _, qid := range activeOrdinaryQuests(s) {
		cfg := gdconf.GetQuestInfos()[qid]
		rules, ok := questRules(cfg)
		if !ok {
			continue
		}
		q := s.QuestRecord(qid)
		q.Conditions, ok = questConditions(cfg, q)
		if !ok {
			continue
		}
		updated := false
		for _, row := range q.Conditions {
			rule := rules[row.ConditionId]
			if rule == nil || row.Status >= 2 || !eventMatches(cfg, row.ConditionId, rule, event) {
				continue
			}
			key := fmt.Sprintf("%d/%d/%s", qid, row.ConditionId, event.Key)
			if event.Key != "" && s.QuestState().Events[key] {
				continue
			}
			if event.Key != "" && len(s.QuestState().Events) > 4096 {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
			next := min(uint64(rule.CountParam), uint64(row.Progress)+uint64(event.Amount))
			if event.Absolute {
				next = min(uint64(rule.CountParam), max(uint64(row.Progress), uint64(event.Amount)))
			}
			if next == uint64(row.Progress) {
				continue
			}
			row.Progress = uint32(next)
			if row.Progress >= uint32(rule.CountParam) {
				row.Status = 2
			}
			updated = true
			if event.Key != "" {
				s.QuestState().Events[key] = true
			}
		}
		if !updated {
			continue
		}
		completed := questObjectives(cfg, q)
		if completed {
			if q.CompleteCount == math.MaxUint32 {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
			q.CompleteCount++
			if cfg.Config.NewType == 2 {
				if def, ok := gdconf.GetMapDailyDefinitions()[qid]; ok {
					s.RecordActivityEvent(104, def.SceneID, 1)
					s.RecordActivityEvent(162, def.SceneID, 1)
				}
			}
			q.Status = 2
		}
		if !s.SetQuestRecord(q) {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		changed[qid] = true
		if completed && cfg.Config.IsImmedReward {
			items, delta, status := payQuestStep(s, cfg)
			if status != 1 {
				return nil, nil, status
			}
			granted = append(granted, items...)
			notice = append(notice, delta...)
			activateNextQuest(s, uint32(cfg.Config.QuestGroup), changed)
		}
	}
	return granted, notice, 1
}

func (g *Game) questNotice(s *model.Player, changed map[uint32]bool, items []*proto.ItemDetail) {
	if len(changed) > 0 {
		ids := make([]uint32, 0, len(changed))
		for id := range changed {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		n := &proto.QuestNotice{Status: 1}
		for _, id := range ids {
			if q := s.QuestRecord(id); q != nil {
				n.Quests = append(n.Quests, q)
			}
		}
		g.send(s, 0, n)
		g.sendSceneFlagChanges(s)
	}
	if len(items) > 0 {
		g.PackNoticeByItems(s, items)
		if s.GameplayLevel != nil && hasPositiveExperienceUpdate(items) {
			g.send(s, 0, &proto.PlayerLevelExpNotice{Status: 1, Level: s.GameplayLevel.Level, Exp: s.GameplayLevel.Exp})
		}
		g.send(s, 0, &proto.PlayerUnlockFunctionNotice{Status: 1, UnlockFunctions: s.GetUnlockFunctions()})
	}
}

func (g *Game) questPositiveEvent(s *model.Player, event questEvent) proto.StatusCode {
	if len(activeOrdinaryQuests(s)) == 0 {
		return 1
	}
	changed := map[uint32]bool{}
	_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		a, b, status := applyQuestEvent(p, event, changed)
		if status != 1 {
			return nil, nil, status
		}
		c, d, status := refreshQuestFacts(p, event.Scene, changed)
		return append(a, c...), append(b, d...), status
	})
	if status == 1 {
		g.questNotice(s, changed, notice)
	} else {
		log.Game.Warnf("quest event not committed: kind=%d param=%d scene=%d status=%d", event.Kind, event.Param, event.Scene, status)
	}
	return status
}

func (g *Game) AcceptQuest(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AcceptQuestReq)
	req = androidFirstQuest(req)
	rsp := &proto.AcceptQuestRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if code := g.ensureMapDailyActivation(s, 0, time.Now(), true); code != 1 {
		rsp.Status = code
		return
	}
	cfg := gdconf.GetQuestInfos()[req.QuestId]
	questType := req.QuestType
	// This NPC UI sends 0. Normalize only a real linked Delegate offer; all
	// original level/scene/previous-step gates still run below.
	if questType == 0 && cfg != nil && cfg.Config.NewType == 8 && len(gdconf.GetDelegateQuestOffers(req.QuestId)) > 0 {
		questType = 8
	}
	rsp.Status = questAcceptable(s, cfg, questType)
	if rsp.Status != 1 {
		return
	}
	if old := s.QuestRecord(req.QuestId); old != nil && old.Status >= 1 {
		if old.Status != 1 {
			rsp.Quest = old
			return
		}
	}
	changed := map[uint32]bool{}
	_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if _, ok := initializeQuest(p, cfg); !ok {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		changed[req.QuestId] = true
		return refreshQuestFacts(p, g.worldHistoryScene(s), changed)
	})
	rsp.Status = status
	if rsp.Status == 1 {
		rsp.Quest = s.QuestRecord(req.QuestId)
		g.questNotice(s, changed, notice)
	}
}

func (g *Game) NpcTalk(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.NpcTalkReq)
	rsp := &proto.NpcTalkRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if msg.PacketId != 0 {
		if cached, ok := s.LifeActionReplay(msg.PacketId, req); ok {
			if previous, valid := cached.(*proto.NpcTalkRsp); valid {
				restoreReply(rsp, previous)
			}
			return
		}
	}
	e := questEvent{Amount: 1, Scene: g.worldHistoryScene(s), Key: fmt.Sprintf("talk/%s/%d/%d", s.LoginUUID, msg.EnsureIngressID(), req.Id)}
	if req.TalkType == 0 {
		e.Kind = 37
		e.Condition = req.Id
	} else if req.TalkType == 1 {
		e.Kind = 40
		e.Param = req.Id
	} else {
		return
	}
	if e.Scene == 0 {
		return
	}
	matched := false
	for _, id := range activeOrdinaryQuests(s) {
		cfg := gdconf.GetQuestInfos()[id]
		rules, ok := questRules(cfg)
		if !ok {
			continue
		}
		for cid, rule := range rules {
			if eventMatches(cfg, cid, rule, e) {
				matched = true
			}
		}
	}
	if !matched {
		if req.TalkType == 1 && androidStoryCue(s, e.Scene, req.Id) {
			rsp.Status = proto.StatusCode_StatusCode_Ok
		}
		return
	}
	rsp.Status = g.questPositiveEvent(s, e)
	if rsp.Status == 1 && msg.PacketId != 0 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
}

func (g *Game) ClaimQuestReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ClaimQuestRewardReq)
	if req.QuestType == 4 {
		g.claimDailyQuest(s, msg)
		return
	}
	if req.QuestType == 7 {
		g.claimRandomTask(s, msg)
		return
	}
	rsp := &proto.ClaimQuestRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if code := g.ensureMapDailyActivation(s, 0, time.Now(), true); code != 1 {
		rsp.Status = code
		return
	}
	defer func() {
		if def, daily := gdconf.GetMapDailyDefinitions()[req.QuestId]; daily {
			row := s.QuestRecord(req.QuestId)
			log.Game.Infof("map daily claim: quest=%d type=%d date=%s scene=%d selected=%v row_status=%d day_claimed=%v result=%d", req.QuestId, req.QuestType, model.MapDailyDayKey(time.Now()), def.SceneID, s.IsMapDailyQuest(req.QuestId), row.GetStatus(), s.MapDailyClaimed(req.QuestId), rsp.Status)
		}
	}()
	changed := map[uint32]bool{}
	var notice []*proto.ItemDetail
	rsp.Items, notice, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		switch req.QuestType {
		case proto.EQuestType_EQuestType_MainQuest:
			var story *excel.StoryConfigure
			var chapterID uint32
			for cid, ch := range gdconf.GetStoryChapters() {
				if row := ch.StoryList[req.QuestId]; row != nil {
					story = row
					chapterID = cid
					break
				}
			}
			if story == nil {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			if p.QuestClaimed(questStoryKey(req.QuestId)) || sourceStoryClaimed(p, chapterID, req.QuestId) {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			if !questChainFinished(p, uint32(story.QuestID)) {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			// A finished source chain alone is not proof of an unpaid story.
			// A newly settled local final step is the explicit new entitlement.
			chain := gdconf.GetQuestChain(uint32(story.QuestID))
			if len(chain) == 0 || !p.QuestClaimed(questStepKey(uint32(chain[len(chain)-1].Config.ID))) {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			rewards, ok := questRewardPool(uint32(story.Reward), progressLevel(p))
			if !ok {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			return p.ActivityTransaction(nil, rewards, func(q *model.Player) proto.StatusCode {
				q.QuestState().Claims[questStoryKey(req.QuestId)] = true
				// Refresh the final completed step with the chapter award. Only the
				// successful commit below publishes this to the client.
				changed[uint32(chain[len(chain)-1].Config.ID)] = true
				return 1
			})
		case proto.EQuestType_EQuestType_ExtraQuest:
			if extraForQuest(req.QuestId) == nil {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			chain := gdconf.GetQuestChain(req.QuestId)
			if len(chain) == 0 {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			if p.QuestClaimed(questExtraKey(req.QuestId)) {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			for _, cfg := range chain[:len(chain)-1] {
				if !questFinished(p, uint32(cfg.Config.ID)) {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
			}
			last := chain[len(chain)-1]
			if q := p.QuestRecord(uint32(last.Config.ID)); q != nil && q.Status == 3 {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			items, delta, status := payQuestStep(p, last)
			if status == 1 {
				p.QuestState().Claims[questExtraKey(req.QuestId)] = true
				changed[uint32(last.Config.ID)] = true
			}
			return items, delta, status
		default:
			cfg := gdconf.GetQuestInfos()[req.QuestId]
			if cfg == nil || cfg.Config.NewType != int32(req.QuestType) || (cfg.Config.NewType != 2 && cfg.Config.NewType != 8) {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			if _, ok := questRules(cfg); !ok {
				return nil, nil, proto.StatusCode_StatusCode_ModuleClose
			}
			if _, daily := gdconf.GetMapDailyDefinitions()[req.QuestId]; daily && !p.IsMapDailyQuest(req.QuestId) {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			items, delta, status := payQuestStep(p, cfg)
			if status == 1 {
				changed[req.QuestId] = true
				activateNextQuest(p, uint32(cfg.Config.QuestGroup), changed)
			}
			return items, delta, status
		}
	})
	if rsp.Status == 1 {
		if len(changed) > 0 {
			var ids []uint32
			for id := range changed {
				ids = append(ids, id)
			}
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			rsp.Quest = s.QuestRecord(ids[0])
		}
		g.questNotice(s, changed, notice)
	} else if req.QuestType == 2 {
		if _, daily := gdconf.GetMapDailyDefinitions()[req.QuestId]; daily {
			rsp.Quest = s.QuestRecord(req.QuestId)
			g.questNotice(s, map[uint32]bool{req.QuestId: true}, nil)
		}
	}
}
