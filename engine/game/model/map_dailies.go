package model

import (
	"crypto/sha256"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
	"sort"
	"time"
)

// Owner-authorized repeating Side schedule. Activation, conditions, claims and
// entrance views share one durable day/map slate. Captured history is never
// interpreted as a dated local completion or rewritten by the daily view.
type MapDailyProgress struct {
	Version        uint32                    `json:"version,omitempty"`
	ActiveDay      string                    `json:"activeDay,omitempty"`
	MigrationDay   string                    `json:"migrationDay,omitempty"`
	EnteredScenes  map[uint32]bool           `json:"enteredScenes,omitempty"`
	RetainedLocal  map[uint32]*proto.Quest   `json:"retainedLocal,omitempty"`
	RetainedClaims map[string]bool           `json:"retainedClaims,omitempty"`
	Totals         map[uint32]*MapDailyTotal `json:"totals,omitempty"`
	Days           map[string]*MapDailyDay   `json:"days,omitempty"`
}

type MapDailyTotal struct {
	CompleteCount uint32 `json:"completeCount,omitempty"`
	BonusTimes    uint32 `json:"bonusTimes,omitempty"`
}

func (s *Player) mapDailyTotal(id uint32) MapDailyTotal {
	var total MapDailyTotal
	merge := func(row *proto.Quest) {
		if row != nil {
			total.CompleteCount = max(total.CompleteCount, row.CompleteCount)
			total.BonusTimes = max(total.BonusTimes, row.BonusTimes)
		}
	}
	merge(s.BaseQuestRecord(id))
	merge(s.sourceQuestRecord(id))
	if s.MapDailies != nil {
		if old := s.MapDailies.Totals[id]; old != nil {
			total.CompleteCount = max(total.CompleteCount, old.CompleteCount)
			total.BonusTimes = max(total.BonusTimes, old.BonusTimes)
		}
		for _, day := range s.MapDailies.Days {
			if day != nil {
				merge(day.Quests[id])
			}
		}
	}
	return total
}

func (s *Player) mapDailyRollup(row *proto.Quest) *proto.Quest {
	if row == nil {
		return nil
	}
	if _, known := gdconf.GetMapDailyDefinitions()[row.QuestId]; !known {
		return row
	}
	view := pb.Clone(row).(*proto.Quest)
	total := s.mapDailyTotal(row.QuestId)
	view.CompleteCount = max(view.CompleteCount, total.CompleteCount)
	view.BonusTimes = max(view.BonusTimes, total.BonusTimes)
	return view
}

type MapDailyDay struct {
	AnniversaryBonusQuestID uint32                  `json:"anniversaryBonusQuestId,omitempty"`
	Selections              map[uint32][]uint32     `json:"selections,omitempty"`
	Quests                  map[uint32]*proto.Quest `json:"quests,omitempty"`
	Claims                  map[uint32]bool         `json:"claims,omitempty"`
	Origins                 map[uint32]string       `json:"origins,omitempty"`
	ActivatedAt             int64                   `json:"activatedAt,omitempty"`
}

func MapDailyDayKey(now time.Time) string {
	return now.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
}

func (s *Player) sourceQuestRecord(id uint32) *proto.Quest {
	if s.Progress != nil && s.Progress.Quest != nil {
		for _, row := range s.Progress.Quest.Quests {
			if ordinaryQuest(row) && row.QuestId == id {
				return row
			}
		}
	}
	return nil
}

func (s *Player) mapDailyEligible(def gdconf.MapDailyDefinition) bool {
	if s.QuestSourceAmbiguous(def.QuestID) {
		return false
	}
	return s.mapDailyKnownScene(def.SceneID)
}

func mapDailySceneDefined(scene uint32) bool {
	for _, def := range gdconf.GetMapDailyDefinitions() {
		if def.SceneID == scene {
			return true
		}
	}
	return false
}

func (s *Player) mapDailyKnownScene(scene uint32) bool {
	if s.MapDailies != nil {
		if s.MapDailies.EnteredScenes[scene] {
			return true
		}
		for _, day := range s.MapDailies.Days {
			if day != nil {
				if _, ok := day.Selections[scene]; ok {
					return true
				}
			}
		}
	}
	if s.Scene != nil {
		if row := s.Scene.SceneMap[scene]; row != nil && row.Captured != nil && row.Captured.SceneId == scene {
			return true
		}
	}
	return false
}

func (s *Player) MapDailyActivationNeeded(scene uint32, now time.Time) bool {
	if scene != 0 && mapDailySceneDefined(scene) && (s.MapDailies == nil || !s.MapDailies.EnteredScenes[scene]) {
		return true
	}
	for _, def := range gdconf.GetMapDailyDefinitions() {
		if !s.mapDailyKnownScene(def.SceneID) {
			continue
		}
		day := s.mapDailyDay(now)
		if s.MapDailies == nil || s.MapDailies.Version < 2 || s.MapDailies.Totals == nil || s.MapDailies.ActiveDay != MapDailyDayKey(now) || day == nil {
			return true
		}
		if _, ok := day.Selections[def.SceneID]; !ok {
			return true
		}
	}
	return false
}

// Only call inside a staged synchronous snapshot. A successful real scene entry
// is sufficient for a new account; FullAccess alone never calls this method.
func (s *Player) ActivateMapDailiesAt(scene uint32, now time.Time) (bool, proto.StatusCode) {
	if !s.MapDailyActivationNeeded(scene, now) {
		return false, 1
	}
	if s.MapDailies == nil {
		s.MapDailies = &MapDailyProgress{}
	}
	m := s.MapDailies
	if m.Days == nil {
		m.Days = map[string]*MapDailyDay{}
	}
	key := MapDailyDayKey(now)
	if m.Totals == nil {
		m.Totals = map[uint32]*MapDailyTotal{}
	}
	for id := range gdconf.GetMapDailyDefinitions() {
		total := s.mapDailyTotal(id)
		m.Totals[id] = &total
	}
	if m.Version < 2 {
		m.MigrationDay = key
		m.RetainedLocal = map[uint32]*proto.Quest{}
		m.RetainedClaims = map[string]bool{}
		if s.QuestProgress != nil {
			for id, row := range s.QuestProgress.Quests {
				if _, ok := gdconf.GetMapDailyDefinitions()[id]; ok && ordinaryQuest(row) && row.Status >= 2 {
					m.RetainedLocal[id] = pb.Clone(row).(*proto.Quest)
					for _, prefix := range []string{"step", "first"} {
						claim := fmt.Sprintf("%s:%d", prefix, id)
						if s.QuestProgress.Claims[claim] {
							m.RetainedClaims[claim] = true
						}
					}
				}
			}
		}
	}
	if scene != 0 && mapDailySceneDefined(scene) {
		if m.EnteredScenes == nil {
			m.EnteredScenes = map[uint32]bool{}
		}
		m.EnteredScenes[scene] = true
	}
	day := m.Days[key]
	if day == nil {
		if len(m.Days) >= 4000 {
			return false, proto.StatusCode_StatusCode_SysErr
		}
		day = &MapDailyDay{ActivatedAt: now.UnixMilli()}
		m.Days[key] = day
	}
	if day.Selections == nil {
		day.Selections = map[uint32][]uint32{}
	}
	if day.Quests == nil {
		day.Quests = map[uint32]*proto.Quest{}
	}
	if day.Claims == nil {
		day.Claims = map[uint32]bool{}
	}
	if day.Origins == nil {
		day.Origins = map[uint32]string{}
	}
	for _, def := range gdconf.GetMapDailyDefinitions() {
		if !s.mapDailyKnownScene(def.SceneID) {
			continue
		}
		if _, found := day.Selections[def.SceneID]; !found {
			day.Selections[def.SceneID] = s.MapDailySelectionAt(def.SceneID, now)
		}
	}
	for _, ids := range day.Selections {
		for _, id := range ids {
			def, ok := gdconf.GetMapDailyDefinitions()[id]
			if !ok {
				continue
			}
			if row := day.Quests[id]; row != nil {
				if row.Status == 3 {
					day.Claims[id] = true
				}
				if day.Origins[id] == "" {
					day.Origins[id] = "existing-dated-local-ledger"
				}
				continue
			}
			row := s.freshMapDailyQuest(def)
			origin := "local-daily-activation"
			if key == m.MigrationDay && m.RetainedLocal[id] != nil {
				row = pb.Clone(m.RetainedLocal[id]).(*proto.Quest)
				origin = "retained-local-unknown-day"
				if s.QuestProgress != nil && s.QuestProgress.AcceptedAt[id] > 0 && MapDailyDayKey(time.UnixMilli(s.QuestProgress.AcceptedAt[id])) == key {
					origin = "retained-local-accepted-today"
				}
				if row.Status == 3 || m.RetainedClaims[fmt.Sprintf("step:%d", id)] {
					day.Claims[id] = true
					row.Status = 3
					for _, c := range row.Conditions {
						if c != nil && c.Status == 2 {
							c.Status = 3
						}
					}
				}
			}
			day.Quests[id] = row
			day.Origins[id] = origin
		}
	}
	m.Version = 2
	m.ActiveDay = key
	return true, 1
}

func (s *Player) freshMapDailyQuest(def gdconf.MapDailyDefinition) *proto.Quest {
	total := s.mapDailyTotal(def.QuestID)
	return &proto.Quest{QuestId: def.QuestID, Status: 1, CompleteCount: total.CompleteCount, BonusTimes: total.BonusTimes, Conditions: []*proto.Condition{{ConditionId: def.ConditionID, Status: 1}}}
}

func inactiveMapDailyQuest(row *proto.Quest) *proto.Quest {
	inactive := pb.Clone(row).(*proto.Quest)
	inactive.Status = 0
	for _, c := range inactive.Conditions {
		if c != nil {
			c.Status = 0
		}
	}
	return inactive
}

func (s *Player) mapDailyDay(now time.Time) *MapDailyDay {
	if s.MapDailies == nil {
		return nil
	}
	return s.MapDailies.Days[MapDailyDayKey(now)]
}

// A dated receipt is stronger display evidence than a stale flat Completed
// row. Look only at real calendar keys up to the requested view date. Neither
// this lookup nor the projection rewrites the stored row or its receipt.
func (s *Player) latestMapDailyHistoryAt(id uint32, now time.Time) (*proto.Quest, bool) {
	if s.MapDailies == nil {
		return nil, false
	}
	today, latest := MapDailyDayKey(now), ""
	var row *proto.Quest
	claimed := false
	for key, day := range s.MapDailies.Days {
		if day == nil || key > today || key <= latest {
			continue
		}
		if _, err := time.Parse("2006-01-02", key); err != nil {
			continue
		}
		q := day.Quests[id]
		if !ordinaryQuest(q) || q.QuestId != id {
			continue
		}
		if key == today && q.Status == proto.QuestStatus_QuestStatus_InProgress && !day.Claims[id] {
			if def, known := gdconf.GetMapDailyDefinitions()[id]; known {
				if selected, pinned := day.Selections[def.SceneID]; pinned && !slices.Contains(selected, id) {
					// An inactive preview row cannot supersede an earlier dated completion.
					continue
				}
			}
		}
		latest, row = key, q
		claimed = day.Claims[id] || q.Status == proto.QuestStatus_QuestStatus_Finish
	}
	return row, claimed
}

func mapDailyRewardedView(row *proto.Quest) *proto.Quest {
	view := pb.Clone(row).(*proto.Quest)
	view.Status = proto.QuestStatus_QuestStatus_Finish
	if def, ok := gdconf.GetMapDailyDefinitions()[row.QuestId]; ok {
		found := false
		for _, condition := range view.Conditions {
			if condition != nil && condition.ConditionId == def.ConditionID {
				condition.Status = proto.QuestStatus_QuestStatus_Finish
				condition.Progress = max(condition.Progress, 1)
				found = true
			}
		}
		if !found {
			view.Conditions = append(view.Conditions, &proto.Condition{ConditionId: def.ConditionID, Status: proto.QuestStatus_QuestStatus_Finish, Progress: 1})
		}
	}
	return view
}

func (s *Player) inactiveMapDailyViewAt(row *proto.Quest, now time.Time) *proto.Quest {
	if row == nil {
		return nil
	}
	view := s.paidSideHistoryView(row)
	if historical, claimed := s.latestMapDailyHistoryAt(row.QuestId, now); historical != nil && claimed {
		view = mapDailyRewardedView(view)
	}
	// Old Completed data is retained as evidence, but cannot be collected via
	// today's request when this template is outside today's committed slate.
	if view.Status == proto.QuestStatus_QuestStatus_InProgress || view.Status == proto.QuestStatus_QuestStatus_Completed {
		view = inactiveMapDailyQuest(view)
	}
	return s.mapDailyRollup(view)
}

func (s *Player) MapDailySelectionAt(scene uint32, now time.Time) []uint32 {
	definitions := gdconf.GetMapDailyDefinitions()
	if day := s.mapDailyDay(now); day != nil {
		if ids, found := day.Selections[scene]; found {
			var out []uint32
			for _, id := range ids {
				if def, ok := definitions[id]; ok && def.SceneID == scene && !slices.Contains(out, id) && len(out) < 2 {
					out = append(out, id)
				}
			}
			return out
		}
	}
	var ids []uint32
	for id, def := range definitions {
		if def.SceneID == scene && s.mapDailyEligible(def) {
			ids = append(ids, id)
		}
	}
	// Stable across previews/relogins. A committed day pins the selected set;
	// completing one task never rolls in an extra third task on the same day.
	day := MapDailyDayKey(now)
	sort.Slice(ids, func(i, j int) bool {
		retained := func(id uint32) bool {
			return s.MapDailies != nil && s.MapDailies.MigrationDay == day && s.MapDailies.RetainedLocal[id] != nil
		}
		if retained(ids[i]) != retained(ids[j]) {
			return retained(ids[i])
		}
		a := sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%d/%d", s.PlayerLabel(), day, scene, ids[i])))
		b := sha256.Sum256([]byte(fmt.Sprintf("%d/%s/%d/%d", s.PlayerLabel(), day, scene, ids[j])))
		return string(a[:]) < string(b[:])
	})
	return append([]uint32{}, ids[:min(2, len(ids))]...)
}

func (s *Player) MapDailyQuestAt(id uint32, now time.Time) (*proto.Quest, bool) {
	def, found := gdconf.GetMapDailyDefinitions()[id]
	if !found || s.QuestSourceAmbiguous(id) || !slices.Contains(s.MapDailySelectionAt(def.SceneID, now), id) {
		return nil, false
	}
	if day := s.mapDailyDay(now); day != nil {
		if row := day.Quests[id]; row != nil {
			if day.Claims[id] {
				return s.mapDailyRollup(mapDailyRewardedView(row)), true
			}
			return s.mapDailyRollup(row), true
		}
	}
	return s.freshMapDailyQuest(def), true
}

func (s *Player) IsMapDailyQuest(id uint32) bool {
	_, found := s.MapDailyQuestAt(id, time.Now())
	return found
}

// Called only within the game loop's staged transaction, never by a read view.
func (s *Player) SetQuestRecord(row *proto.Quest) bool {
	if row == nil || !ordinaryQuest(row) {
		return false
	}
	now := time.Now()
	if _, daily := s.MapDailyQuestAt(row.QuestId, now); daily {
		def := gdconf.GetMapDailyDefinitions()[row.QuestId]
		selection := s.MapDailySelectionAt(def.SceneID, now)
		if s.MapDailies == nil {
			s.MapDailies = &MapDailyProgress{Days: map[string]*MapDailyDay{}}
		}
		if s.MapDailies.Days == nil {
			s.MapDailies.Days = map[string]*MapDailyDay{}
		}
		key := MapDailyDayKey(now)
		day := s.MapDailies.Days[key]
		if day == nil {
			if len(s.MapDailies.Days) >= 4000 {
				return false
			}
			day = &MapDailyDay{}
			s.MapDailies.Days[key] = day
		}
		if day.Selections == nil {
			day.Selections = map[uint32][]uint32{}
		}
		if _, found := day.Selections[def.SceneID]; !found {
			day.Selections[def.SceneID] = selection
		}
		if day.Quests == nil {
			day.Quests = map[uint32]*proto.Quest{}
		}
		row = s.mapDailyRollup(row)
		day.Quests[row.QuestId] = pb.Clone(row).(*proto.Quest)
		if s.MapDailies.Totals == nil {
			s.MapDailies.Totals = map[uint32]*MapDailyTotal{}
		}
		s.MapDailies.Totals[row.QuestId] = &MapDailyTotal{CompleteCount: row.CompleteCount, BonusTimes: row.BonusTimes}
		return true
	}
	s.QuestState().Quests[row.QuestId] = pb.Clone(row).(*proto.Quest)
	return true
}

// Anniversary bonuses belong to the dated local run. An old, already-completed
// quest migrated without a known day can settle its original reward only.
func (s *Player) MapDailyAnniversaryEligible(id uint32, dayKey string) bool {
	if s.MapDailies == nil || s.MapDailies.ActiveDay != dayKey {
		return false
	}
	day := s.MapDailies.Days[dayKey]
	if day == nil || day.AnniversaryBonusQuestID != 0 || day.Claims[id] || day.Quests[id].GetStatus() != proto.QuestStatus_QuestStatus_Completed {
		return false
	}
	if day.Origins[id] == "retained-local-unknown-day" {
		original := s.MapDailies.RetainedLocal[id]
		return original != nil && original.Status == proto.QuestStatus_QuestStatus_InProgress
	}
	return true
}

func (s *Player) MapDailyClaimed(id uint32) bool {
	day := s.mapDailyDay(time.Now())
	return day != nil && day.Claims[id]
}

func (s *Player) MarkMapDailyClaimed(id uint32) bool {
	if !s.IsMapDailyQuest(id) {
		return false
	}
	day := s.mapDailyDay(time.Now())
	if day == nil {
		return false
	}
	if day.Claims == nil {
		day.Claims = map[uint32]bool{}
	}
	day.Claims[id] = true
	return true
}

func (s *Player) MapDailyFirstKnownUnclaimed(id uint32) bool {
	row := s.sourceQuestRecord(id)
	base := s.BaseQuestRecord(id)
	return row != nil && (row.Status == 1 && row.CompleteCount == 0 || row.Status == 2) && row.BonusTimes == 0 && base != nil && base.Status != 3 && base.BonusTimes == 0 && !s.QuestClaimed(fmt.Sprintf("first:%d", id)) && !s.QuestClaimed(fmt.Sprintf("step:%d", id))
}

func (s *Player) mapDailyQuestView(info *proto.QuestDetail, now time.Time) *proto.QuestDetail {
	rows := map[uint32]*proto.Quest{}
	for id, def := range gdconf.GetMapDailyDefinitions() {
		if slices.Contains(s.MapDailySelectionAt(def.SceneID, now), id) {
			if row, ok := s.MapDailyQuestAt(id, now); ok {
				rows[id] = row
			}
		}
	}
	seen := map[uint32]bool{}
	for i, row := range info.Quests {
		if ordinaryQuest(row) && !s.QuestSourceAmbiguous(row.QuestId) {
			if replacement := rows[row.QuestId]; replacement != nil {
				info.Quests[i] = pb.Clone(replacement).(*proto.Quest)
				seen[row.QuestId] = true
			} else if _, known := gdconf.GetMapDailyDefinitions()[row.QuestId]; known {
				info.Quests[i] = s.inactiveMapDailyViewAt(row, now)
				seen[row.QuestId] = true
			} else {
				info.Quests[i] = s.mapDailyRollup(s.paidSideHistoryView(row))
			}
		}
	}
	var ids []uint32
	for id := range rows {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	// A newly created account may have no flat/source row for yesterday's
	// completed daily. Still publish its inactive/paid projection so a cached
	// client row is corrected at rollover and after a stale request.
	for id := range gdconf.GetMapDailyDefinitions() {
		if seen[id] || rows[id] != nil || s.QuestSourceAmbiguous(id) {
			continue
		}
		if historical, _ := s.latestMapDailyHistoryAt(id, now); historical != nil {
			rows[id] = s.inactiveMapDailyViewAt(historical, now)
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		info.Quests = append(info.Quests, rows[id])
	}
	return info
}

func (s *Player) mapDailyFlagAllowlist(scene uint32) (map[uint32]bool, bool) {
	return s.mapDailyFlagAllowlistAt(scene, time.Now())
}

func (s *Player) mapDailyFlagAllowlistAt(scene uint32, now time.Time) (map[uint32]bool, bool) {
	allowed := map[uint32]bool{}
	if !s.mapDailyKnownScene(scene) {
		return allowed, false
	}
	for _, id := range s.MapDailySelectionAt(scene, now) {
		allowed[gdconf.GetMapDailyDefinitions()[id].FlagID] = true
	}
	// Explicit currently visible Main/Extra Flag resources are independent of
	// the daily cap. A same-named QuestAsset is never treated as a Flag binding.
	_, story := s.questFlagVisibilityByTypeAt(scene, false, now)
	for id, visible := range story {
		allowed[id] = allowed[id] || visible
	}
	return allowed, true
}

func scheduledMapMission(flagID uint32) bool {
	flag := gdconf.GetFlagConfigure(flagID)
	if flag == nil || len(flag.FlagGroupInfo) == 0 {
		return false
	}
	for _, part := range flag.FlagGroupInfo {
		switch part.NewMissionType {
		case 0, 2, 3, 4, 6:
		default:
			return false // scenic spots and dungeon entrances keep their own gates.
		}
	}
	return true
}
