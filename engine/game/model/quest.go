package model

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"sort"
	"time"
)

// Local progress and payments never rewrite the immutable source archive or
// infer a paid reward from an old CompleteCount. Claim keys name their layer:
// step / first / story / extra. The actual grant and key commit together.
type QuestProgress struct {
	Quests     map[uint32]*proto.Quest `json:"quests,omitempty"`
	Claims     map[string]bool         `json:"claims,omitempty"`
	AcceptedAt map[uint32]int64        `json:"acceptedAt,omitempty"`
	Events     map[string]bool         `json:"events,omitempty"`
}

func (s *Player) QuestState() *QuestProgress {
	if s.QuestProgress == nil {
		s.QuestProgress = &QuestProgress{}
	}
	q := s.QuestProgress
	if q.Quests == nil {
		q.Quests = map[uint32]*proto.Quest{}
	}
	if q.Claims == nil {
		q.Claims = map[string]bool{}
	}
	if q.AcceptedAt == nil {
		q.AcceptedAt = map[uint32]int64{}
	}
	if q.Events == nil {
		q.Events = map[string]bool{}
	}
	return q
}

func (s *Player) QuestRecord(id uint32) *proto.Quest {
	return s.QuestRecordAt(id, time.Now())
}

func (s *Player) QuestRecordAt(id uint32, now time.Time) *proto.Quest {
	if row := s.DailyQuestRecord(id); row != nil {
		return row
	}
	if row := s.RandomTaskQuestAt(id, now); row != nil {
		return row
	}
	if row, found := s.MapDailyQuestAt(id, now); found {
		return row
	}
	row := s.BaseQuestRecord(id)
	if _, scheduled := gdconf.GetMapDailyDefinitions()[id]; scheduled {
		if row == nil {
			row, _ = s.latestMapDailyHistoryAt(id, now)
		}
		return s.inactiveMapDailyViewAt(row, now)
	}
	return row
}

// A local flat receipt proves a historical Side reward was paid. Reconcile an
// inconsistent old Completed row for display only, outside the dated daily
// overlay; cumulative source BonusTimes alone does not prove today's claim.
func (s *Player) paidSideHistoryView(row *proto.Quest) *proto.Quest {
	if row == nil || row.Status != 2 {
		return row
	}
	if _, daily := gdconf.GetMapDailyDefinitions()[row.QuestId]; !daily || !s.QuestClaimed(fmt.Sprintf("step:%d", row.QuestId)) {
		return row
	}
	view := pb.Clone(row).(*proto.Quest)
	view.Status = 3
	for _, c := range view.Conditions {
		if c != nil && c.Status == 2 {
			c.Status = 3
		}
	}
	return view
}

func (s *Player) BaseQuestRecord(id uint32) *proto.Quest {
	if id == 0 {
		return nil
	}
	if s.QuestProgress != nil && ordinaryQuest(s.QuestProgress.Quests[id]) {
		return pb.Clone(s.QuestProgress.Quests[id]).(*proto.Quest)
	}
	if s.Progress != nil && s.Progress.Quest != nil {
		for _, row := range s.Progress.Quest.Quests {
			if ordinaryQuest(row) && row.QuestId == id {
				return pb.Clone(row).(*proto.Quest)
			}
		}
	}
	return nil
}

func ordinaryQuest(row *proto.Quest) bool {
	if row == nil || row.QuestId == 0 || row.ActivityId != 0 {
		return false
	}
	cfg := gdconf.GetQuestInfos()[row.QuestId]
	return cfg != nil && (cfg.Config.NewType == 1 || cfg.Config.NewType == 2 || cfg.Config.NewType == 8 || cfg.Config.NewType == 9)
}

func (s *Player) QuestSourceAmbiguous(id uint32) bool {
	if s.Progress == nil || s.Progress.Quest == nil {
		return false
	}
	var first *proto.Quest
	for _, row := range s.Progress.Quest.Quests {
		if !ordinaryQuest(row) || row.QuestId != id {
			continue
		}
		if first != nil && !pb.Equal(first, row) {
			return true
		}
		first = row
	}
	return false
}

func (s *Player) QuestClaimed(key string) bool {
	return s.QuestProgress != nil && s.QuestProgress.Claims[key]
}

func (s *Player) GetQuestDetail() *proto.QuestDetail {
	return s.GetQuestDetailAt(time.Now())
}

func (s *Player) GetQuestDetailAt(now time.Time) *proto.QuestDetail {
	info := &proto.QuestDetail{Chapters: []*proto.Chapter{}, Quests: []*proto.Quest{}}
	if s.Progress != nil && s.Progress.Quest != nil {
		info = pb.Clone(s.Progress.Quest).(*proto.QuestDetail)
	}
	if s.QuestProgress == nil {
		return s.dailyQuestView(s.randomTaskQuestView(s.mapDailyQuestView(info, now), now), now)
	}
	// Zero-ID, activity, unknown and duplicate source rows retain their order and
	// full fields. Overlay only explicitly recognized local ordinary quest rows.
	seen := map[uint32]bool{}
	for i, row := range info.Quests {
		if !ordinaryQuest(row) || s.QuestSourceAmbiguous(row.QuestId) {
			continue
		}
		if local := s.QuestProgress.Quests[row.QuestId]; ordinaryQuest(local) {
			info.Quests[i] = pb.Clone(local).(*proto.Quest)
			seen[row.QuestId] = true
		}
	}
	var appendIDs []uint32
	for id, q := range s.QuestProgress.Quests {
		if ordinaryQuest(q) && !seen[id] && !s.QuestSourceAmbiguous(id) {
			appendIDs = append(appendIDs, id)
		}
	}
	sort.Slice(appendIDs, func(i, j int) bool { return appendIDs[i] < appendIDs[j] })
	for _, id := range appendIDs {
		info.Quests = append(info.Quests, pb.Clone(s.QuestProgress.Quests[id]).(*proto.Quest))
	}
	for chapterID, chapter := range gdconf.GetStoryChapters() {
		for storyID := range chapter.StoryList {
			if !s.QuestClaimed(questStoryKey(storyID)) {
				continue
			}
			var out *proto.Chapter
			for _, c := range info.Chapters {
				if c.ChapterId == chapterID {
					out = c
					break
				}
			}
			if out == nil {
				out = &proto.Chapter{ChapterId: chapterID}
				info.Chapters = append(info.Chapters, out)
			}
			out.RewardedStoryIds = unionIDs(out.RewardedStoryIds, []uint32{storyID})
		}
	}
	return s.dailyQuestView(s.randomTaskQuestView(s.mapDailyQuestView(info, now), now), now)
}

func questStoryKey(id uint32) string { return fmt.Sprintf("story:%d", id) }

// Kept for legacy source compatibility; never used to synthesize saved history.
func (s *Player) legacyCompletedQuestDetail() *proto.QuestDetail {
	info := &proto.QuestDetail{
		Chapters:                make([]*proto.Chapter, 0),
		DailyQuestBonusDayLeft:  nil,
		DailyQuestBonusWeekLeft: nil,
		RandomQuestBonusLeft:    nil,
		Quests:                  make([]*proto.Quest, 0),
	}
	for chapterId, chapterInfo := range gdconf.GetStoryChapters() {
		chapter := &proto.Chapter{
			ChapterId:        chapterId,
			RewardedStoryIds: make([]uint32, 0),
		}
		for StoryId, _ := range chapterInfo.StoryList {
			chapter.RewardedStoryIds = append(chapter.RewardedStoryIds, StoryId)
		}
		alg.AddList(&info.Chapters, chapter)
	}
	for questId, questInfo := range gdconf.GetQuestInfos() {
		if proto.EQuestType(questInfo.Config.NewType) != proto.EQuestType_EQuestType_MainQuest {
			continue
		}
		quest := &proto.Quest{
			QuestId:       questId,
			Conditions:    make([]*proto.Condition, 0),
			Status:        proto.QuestStatus_QuestStatus_Finish,
			CompleteCount: 1,
			BonusTimes:    1,
			ActivityId:    0,
		}
		for _, set := range questInfo.ConditionSetGroup.QuestConditionSet {
			for _, achieveConditionID := range set.AchieveConditionID {
				alg.AddList(&quest.Conditions, &proto.Condition{
					ConditionId: uint32(achieveConditionID),
					Progress:    1,
					Status:      proto.QuestStatus_QuestStatus_Finish,
				})
			}
		}
		alg.AddList(&info.Quests, quest)
	}

	return info
}

func (s *Player) GetPlayerQuestionnaireInfo() *proto.PlayerQuestionnaireInfo {
	return &proto.PlayerQuestionnaireInfo{
		ToFill: make([]*proto.QuestionnaireBrief, 0),
	}
}
