package model

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Type4 is the top task panel's daily commission page, separate from NPC8,
// per-map Side2 and the blessing header's four-slot Type7 tasks.
type DailyQuestRound struct {
	ID                  uint64       `json:"id"`
	Quest               *proto.Quest `json:"quest"`
	PreferredMultiplier uint32       `json:"preferred_multiplier,omitempty"`
	CompletedHere       bool         `json:"completed_here,omitempty"`
	Paid                bool         `json:"paid,omitempty"`
	Created             int64        `json:"created"`
	PaidAt              int64        `json:"paid_at,omitempty"`
}
type DailyReceipt struct {
	Round            uint64
	Quest            uint32
	Created, PaidAt  int64
	Bonus, Completed uint32
}
type DailyQuestProgress struct {
	PaidHistory []DailyReceipt `json:"paidHistory,omitempty"`
	Revision    uint64         `json:"revision,omitempty"`

	Version     uint32                      `json:"version"`
	NextRound   uint64                      `json:"next_round"`
	Initialized bool                        `json:"initialized"`
	ActiveDay   string                      `json:"active_day"`
	ActiveWeek  string                      `json:"active_week"`
	Slots       []uint64                    `json:"slots"`
	Rounds      map[uint64]*DailyQuestRound `json:"rounds"`
	Totals      map[uint32]uint32           `json:"totals"`
	DayUsed     map[string][3]uint32        `json:"day_used"`
	WeekUsed    map[string][3]uint32        `json:"week_used"`
}

func DailyQuestDayKey(now time.Time) string { return now.In(activityZone).Format("2006-01-02") }
func DailyQuestWeekKey(now time.Time) string {
	t := now.In(activityZone)
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format("2006-01-02")
}
func (s *Player) DailyQuestRound(id uint32) *DailyQuestRound {
	if s.DailyQuests == nil {
		return nil
	}
	for _, rid := range s.DailyQuests.Slots {
		if r := s.DailyQuests.Rounds[rid]; r != nil && !r.Paid && r.Quest != nil && r.Quest.QuestId == id {
			return r
		}
	}
	return nil
}
func (s *Player) DailyQuestRecord(id uint32) *proto.Quest {
	if r := s.DailyQuestRound(id); r != nil {
		return pb.Clone(r.Quest).(*proto.Quest)
	}
	return nil
}
func (s *Player) dailyQuestRemaining(now time.Time) ([3]uint32, [3]uint32) {
	var day, week [3]uint32
	c := gdconf.GetDailyQuestCatalog()
	if c == nil {
		return day, week
	}
	var du, wu [3]uint32
	if s.DailyQuests != nil {
		du = s.DailyQuests.DayUsed[DailyQuestDayKey(now)]
		wu = s.DailyQuests.WeekUsed[DailyQuestWeekKey(now)]
	}
	for i, r := range c.BonusRows {
		day[i] = r.DayLimit - min(r.DayLimit, du[i])
		week[i] = r.WeekLimit - min(r.WeekLimit, wu[i])
	}
	return day, week
}
func (s *Player) DailyQuestBonusAt(now time.Time) (*proto.DailyQuestBonus, *proto.DailyQuestBonus) {
	d, w := s.dailyQuestRemaining(now)
	return &proto.DailyQuestBonus{Bonus1Left: min(d[0], w[0]), Bonus2Left: min(d[1], w[1]), Bonus3Left: min(d[2], w[2])}, &proto.DailyQuestBonus{Bonus1Left: w[0], Bonus2Left: w[1], Bonus3Left: w[2]}
}
func (s *Player) assignDailyQuestMultipliers(now time.Time) {
	c := gdconf.GetDailyQuestCatalog()
	if c == nil || s.DailyQuests == nil {
		return
	}
	d, w := s.dailyQuestRemaining(now)
	left := [3]uint32{min(d[0], w[0]), min(d[1], w[1]), min(d[2], w[2])}
	assigned := map[uint64]bool{}
	// Honor a source round's already displayed multiplier where the declared
	// local quotas permit it. Reserve across all current slots before filling
	// unassigned slots; a second twenty-times round cannot overbook one quota.
	for i, tier := range c.BonusRows {
		for _, id := range s.DailyQuests.Slots {
			r := s.DailyQuests.Rounds[id]
			if r != nil && !r.Paid && r.Quest != nil && !assigned[id] && r.PreferredMultiplier == tier.Multiplier && left[i] > 0 {
				r.Quest.BonusTimes = tier.Multiplier
				assigned[id] = true
				left[i]--
			}
		}
	}
	for _, id := range s.DailyQuests.Slots {
		r := s.DailyQuests.Rounds[id]
		if r == nil || r.Paid || r.Quest == nil || assigned[id] {
			continue
		}
		r.Quest.BonusTimes = c.FallbackMultiplier
		for i, tier := range c.BonusRows {
			if left[i] > 0 {
				r.Quest.BonusTimes = tier.Multiplier
				left[i]--
				break
			}
		}
	}
}
func (s *Player) dailyQuestSourceAmbiguous(id uint32) bool {
	if s.Progress == nil || s.Progress.Quest == nil {
		return false
	}
	var first *proto.Quest
	for _, q := range s.Progress.Quest.Quests {
		if q == nil || q.ActivityId != 0 || q.QuestId != id {
			continue
		}
		if first != nil && !pb.Equal(first, q) {
			return true
		}
		first = q
	}
	return false
}

func (s *Player) dailyQuestCanReach(d *gdconf.DailyQuestDefinition) bool {
	if d == nil || !d.Supported {
		return false
	}
	if d.Kind == 3 {
		return len(d.Params) == 1 && d.Params[0] > 0 && s.CanEnterScene(uint32(d.Params[0]))
	}
	return true
}
func (s *Player) newDailyQuestRound(d *gdconf.DailyQuestDefinition, source *proto.Quest, now time.Time) proto.StatusCode {
	p := s.DailyQuests
	if p.NextRound == math.MaxUint64 || len(p.Rounds) >= 200000 {
		return proto.StatusCode_StatusCode_SysErr
	}
	p.NextRound++
	q := &proto.Quest{QuestId: d.QuestID, Status: 1, CompleteCount: p.Totals[d.QuestID], Conditions: []*proto.Condition{{ConditionId: d.ConditionID, Status: 1}}}
	preferred := uint32(0)
	if source != nil {
		q = pb.Clone(source).(*proto.Quest)
		q.CompleteCount = max(q.CompleteCount, p.Totals[d.QuestID])
		preferred = q.BonusTimes
	}
	r := &DailyQuestRound{ID: p.NextRound, Quest: q, PreferredMultiplier: preferred, Created: now.UnixMilli()}
	p.Rounds[r.ID] = r
	p.Slots = append(p.Slots, r.ID)
	return 1
}
func (s *Player) fillDailyQuestSlots(now time.Time, exclude uint32) proto.StatusCode {
	c, p := gdconf.GetDailyQuestCatalog(), s.DailyQuests
	for uint32(len(p.Slots)) < c.MaxActive {
		type candidate struct {
			id  uint32
			key string
		}
		var list []candidate
		for _, id := range c.SupportedIDs {
			if id == exclude || s.DailyQuestRound(id) != nil || s.dailyQuestSourceAmbiguous(id) || !s.dailyQuestCanReach(c.Quests[id]) {
				continue
			}
			sum := sha256.Sum256([]byte(fmt.Sprintf("daily4/%d/%d/%s/%d", s.UserId, p.NextRound, DailyQuestDayKey(now), id)))
			list = append(list, candidate{id, hex.EncodeToString(sum[:])})
		}
		if len(list) == 0 {
			return 1
		}
		sort.Slice(list, func(i, j int) bool { return list[i].key < list[j].key })
		if code := s.newDailyQuestRound(c.Quests[list[0].id], nil, now); code != 1 {
			return code
		}
	}
	return 1
}
// Local unlocks are PlayerUnlock row IDs. Older imported profiles may
// already contain the function enum, which remains valid evidence.
func (s *Player) dailyQuestFunctionUnlocked() bool {
	const daily = proto.EUnlockFunctionType_EUnlockFunctionType_DailyQuest
	for _, id := range s.GetUnlockFunctions() {
		if id == uint32(daily) {
			return true
		}
		if row := gdconf.GetPlayerUnlockConfigure(int32(id)); row != nil && row.NewUnlockFunctionType == int32(daily) {
			return true
		}
	}
	return false
}

func (s *Player) EnsureDailyQuestsAt(now time.Time) proto.StatusCode {
	c := gdconf.GetDailyQuestCatalog()
	if c == nil {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	// An imported active row is personal evidence. A brand-new account needs
	// the real DailyQuest function31 before receiving a local schedule.
	source := map[uint32]*proto.Quest{}
	ambiguous := map[uint32]bool{}
	if s.Progress != nil && s.Progress.Quest != nil {
		for _, q := range s.Progress.Quest.Quests {
			if q == nil || q.ActivityId != 0 || c.Quests[q.QuestId] == nil {
				continue
			}
			if old := source[q.QuestId]; old != nil && !pb.Equal(old, q) {
				ambiguous[q.QuestId] = true
			}
			source[q.QuestId] = q
		}
	}
	activeSource := false
	for id, q := range source {
		d := c.Quests[id]
		if !ambiguous[id] && d.Supported && q.Status == 1 && len(q.Conditions) == 1 && q.Conditions[0] != nil && q.Conditions[0].ConditionId == d.ConditionID && q.Conditions[0].Status == 1 {
			activeSource = true
		}
	}
	if s.DailyQuests == nil && !activeSource && !s.dailyQuestFunctionUnlocked() {
		return 1
	}
	if s.DailyQuests == nil {
		s.DailyQuests = &DailyQuestProgress{Version: 1, Rounds: map[uint64]*DailyQuestRound{}, Totals: map[uint32]uint32{}, DayUsed: map[string][3]uint32{}, WeekUsed: map[string][3]uint32{}}
	}
	p := s.DailyQuests
	if p.Version != 1 {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	if p.Rounds == nil {
		p.Rounds = map[uint64]*DailyQuestRound{}
	}
	if p.Totals == nil {
		p.Totals = map[uint32]uint32{}
	}
	if p.DayUsed == nil {
		p.DayUsed = map[string][3]uint32{}
	}
	if p.WeekUsed == nil {
		p.WeekUsed = map[string][3]uint32{}
	}
	if len(p.DayUsed) > 4000 || len(p.WeekUsed) > 800 {
		return proto.StatusCode_StatusCode_SysErr
	}
	p.compactSettled()
	p.ActiveDay, p.ActiveWeek = DailyQuestDayKey(now), DailyQuestWeekKey(now)
	for id, q := range source {
		p.Totals[id] = max(p.Totals[id], q.CompleteCount)
	}
	if !p.Initialized {
		var ids []uint32
		for id, q := range source {
			if !ambiguous[id] && q.Status == 1 {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		for _, id := range ids {
			d, q := c.Quests[id], source[id]
			if d == nil || !d.Supported || len(q.Conditions) != 1 || q.Conditions[0] == nil || q.Conditions[0].ConditionId != d.ConditionID || q.Conditions[0].Status != 1 {
				continue
			}
			if uint32(len(p.Slots)) >= c.MaxActive {
				break
			}
			if code := s.newDailyQuestRound(d, q, now); code != 1 {
				return code
			}
		}
		p.Initialized = true
	}
	if code := s.fillDailyQuestSlots(now, 0); code != 1 {
		return code
	}
	for _, id := range p.Slots {
		if r := p.Rounds[id]; r != nil && r.Quest != nil {
			r.Quest.CompleteCount = max(r.Quest.CompleteCount, p.Totals[r.Quest.QuestId])
		}
	}
	s.assignDailyQuestMultipliers(now)
	return 1
}
func (s *Player) RecordDailyQuestEventAt(kind int32, param uint32, n uint64, now time.Time) {
	p, c := s.DailyQuests, gdconf.GetDailyQuestCatalog()
	if p == nil || p.Version != 1 || c == nil || n == 0 {
		return
	}
	for _, rid := range p.Slots {
		r := p.Rounds[rid]
		if r == nil || r.Paid || r.Quest == nil || r.Quest.Status != 1 {
			continue
		}
		d := c.Quests[r.Quest.QuestId]
		if d == nil || !d.Supported || d.Kind != kind || len(d.Params) == 1 && uint32(d.Params[0]) != param || len(r.Quest.Conditions) != 1 {
			continue
		}
		row := r.Quest.Conditions[0]
		if row == nil || row.ConditionId != d.ConditionID || row.Status != 1 || p.Totals[d.QuestID] == math.MaxUint32 {
			continue
		}
		p.Revision++
		row.Progress = uint32(min(d.Target, uint64(row.Progress)+min(n, uint64(math.MaxUint32))))
		if uint64(row.Progress) >= d.Target {
			row.Status = 2
			r.Quest.Status = 2
			r.CompletedHere = true
			s.recordActivityCountersAt(int32(proto.EAchieveCondition_EAchieveCondition_DailyQuestNum), d.QuestID, 1, now)
			p.Totals[d.QuestID]++
			r.Quest.CompleteCount = p.Totals[d.QuestID]
		}
	}
}
func (s *Player) dailyQuestView(info *proto.QuestDetail, now time.Time) *proto.QuestDetail {
	if s.DailyQuests == nil {
		return info
	}
	c := gdconf.GetDailyQuestCatalog()
	if c == nil {
		return info
	}
	latest := map[uint32]*proto.Quest{}
	latestID := map[uint32]uint64{}
	for _, r := range s.DailyQuests.Rounds {
		if r != nil && r.Quest != nil && r.Paid {
			if latestID[r.Quest.QuestId] < r.ID {
				latestID[r.Quest.QuestId] = r.ID
				latest[r.Quest.QuestId] = r.Quest
			}
		}
	}
	for _, rid := range s.DailyQuests.Slots {
		if r := s.DailyQuests.Rounds[rid]; r != nil && r.Quest != nil {
			latest[r.Quest.QuestId] = r.Quest
		}
	}
	seen := map[uint32]bool{}
	for i, q := range info.Quests {
		if q == nil || q.ActivityId != 0 || c.Quests[q.QuestId] == nil {
			continue
		}
		if local := latest[q.QuestId]; local != nil {
			info.Quests[i] = pb.Clone(local).(*proto.Quest)
			seen[q.QuestId] = true
		} else if q.Status == 1 || q.Status == 2 {
			info.Quests[i] = inactiveRandomTask(q)
		}
	}
	var ids []uint32
	for id := range latest {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		info.Quests = append(info.Quests, pb.Clone(latest[id]).(*proto.Quest))
	}
	info.DailyQuestBonusDayLeft, info.DailyQuestBonusWeekLeft = s.DailyQuestBonusAt(now)
	return info
}
func (s *Player) DailyQuestNoticeAt(now time.Time) *proto.QuestNotice {
	n := &proto.QuestNotice{Status: 1}
	c := gdconf.GetDailyQuestCatalog()
	if c == nil {
		return n
	}
	for _, q := range s.GetQuestDetailAt(now).Quests {
		if q != nil && q.ActivityId == 0 && c.Quests[q.QuestId] != nil {
			n.Quests = append(n.Quests, q)
		}
	}
	n.DailyQuestDayBonusInfo, _ = s.DailyQuestBonusAt(now)
	return n
}

// Keep the latest paid projection for each quest. Older receipts remain auditable.
func (p *DailyQuestProgress) compactSettled() {
	if len(p.Rounds) < 128 {
		return
	}
	held := map[uint64]bool{}
	for _, id := range p.Slots {
		held[id] = true
	}
	latest := map[uint32]uint64{}
	for id, r := range p.Rounds {
		if r != nil && r.Paid && r.Quest != nil && r.ID == id {
			latest[r.Quest.QuestId] = max(latest[r.Quest.QuestId], id)
		}
	}
	var ids []uint64
	for id, r := range p.Rounds {
		if !held[id] && r != nil && r.Paid && r.Quest != nil && r.ID == id && r.Quest.Status == 3 && latest[r.Quest.QuestId] != id {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		r := p.Rounds[id]
		p.PaidHistory = append(p.PaidHistory, DailyReceipt{id, r.Quest.QuestId, r.Created, r.PaidAt, r.Quest.BonusTimes, r.Quest.CompleteCount})
		delete(p.Rounds, id)
	}
}
func (s *Player) DailyQuestDigestAt(now time.Time) string {
	p := s.DailyQuests
	if p == nil {
		return ""
	}
	day, week := DailyQuestDayKey(now), DailyQuestWeekKey(now)
	// The active projection changes only on activation, progress, payout or rollover.
	return fmt.Sprintf("%s/%s/%d/%d/%v/%v", day, week, p.Revision, p.NextRound, p.DayUsed[day], p.WeekUsed[week])
}
func (s *Player) ClaimDailyQuestAt(id uint32, now time.Time) (*proto.Quest, []*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	var claimed *proto.Quest
	items, notice, code := s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if code := p.EnsureDailyQuestsAt(now); code != 1 {
			return nil, nil, code
		}
		r := p.DailyQuestRound(id)
		c := gdconf.GetDailyQuestCatalog()
		if r == nil || r.Paid || !r.CompletedHere || r.Quest.Status != 2 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		d := c.Quests[id]
		if d == nil || !d.Supported {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		mult := r.Quest.BonusTimes
		tier := -1
		for i, row := range c.BonusRows {
			if row.Multiplier == mult {
				tier = i
			}
		}
		if tier < 0 && mult != c.FallbackMultiplier {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		day, week := p.dailyQuestRemaining(now)
		if tier >= 0 && (day[tier] == 0 || week[tier] == 0) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		rewards := []gdconf.ActivityReward{}
		for _, base := range d.Rewards {
			if base.Min != base.Max || base.Min < 1 || base.Min > 1000000/int64(mult) {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			rewards = append(rewards, gdconf.ActivityReward{ItemID: base.ItemID, ItemNum: base.Min * int64(mult)})
		}
		roundID := r.ID
		return p.ActivityTransaction(nil, rewards, func(q *Player) proto.StatusCode {
			state := q.DailyQuests
			current := state.Rounds[roundID]
			if current == nil || current.Paid || !current.CompletedHere || current.Quest.Status != 2 {
				return proto.StatusCode_StatusCode_AlreadyGotReward
			}
			if tier >= 0 {
				du, wu := state.DayUsed[DailyQuestDayKey(now)], state.WeekUsed[DailyQuestWeekKey(now)]
				du[tier]++
				wu[tier]++
				state.DayUsed[DailyQuestDayKey(now)] = du
				state.WeekUsed[DailyQuestWeekKey(now)] = wu
			}
			state.Revision++
			current.Paid = true
			current.PaidAt = now.UnixMilli()
			current.Quest.Status = 3
			for _, v := range current.Quest.Conditions {
				if v != nil {
					v.Status = 3
				}
			}
			claimed = pb.Clone(current.Quest).(*proto.Quest)
			state.Slots = slices.DeleteFunc(state.Slots, func(v uint64) bool { return v == roundID })
			if code := q.fillDailyQuestSlots(now, id); code != 1 {
				return code
			}
			q.assignDailyQuestMultipliers(now)
			state.compactSettled()
			return 1
		})
	})
	if code != 1 {
		return nil, nil, nil, code
	}
	return claimed, items, notice, 1
}
