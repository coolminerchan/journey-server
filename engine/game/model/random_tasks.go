package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gucooing/lolo/db"
	"maps"
	"math"
	"slices"
	"sort"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

type RandomTaskTotal struct{ Complete, Claimed uint32 }
type RandomExchangeReceipt struct {
	All      bool   `json:"all"`
	Response []byte `json:"response"`
}
type RandomTaskDay struct {
	Tasks     map[uint32]uint32                `json:"tasks"`
	Quests    map[uint32]*proto.Quest          `json:"quests"`
	Claims    map[uint32]bool                  `json:"claims,omitempty"`
	Converted uint32                           `json:"converted,omitempty"`
	Receipts  map[string]RandomExchangeReceipt `json:"receipts,omitempty"`
}
type RandomTaskProgress struct {
	ReviewedDay string                      `json:"reviewedDay,omitempty"`
	Version     uint32                      `json:"version"`
	Days        map[string]*RandomTaskDay   `json:"days"`
	Totals      map[uint32]*RandomTaskTotal `json:"totals,omitempty"`
}

func RandomTaskDayKey(now time.Time) string {
	return now.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
}
func (s *Player) RandomTaskDayAt(now time.Time) *RandomTaskDay {
	if s.RandomTasks == nil {
		return nil
	}
	return s.RandomTasks.Days[RandomTaskDayKey(now)]
}
func (s *Player) ActivateRandomTasksAt(now time.Time) proto.StatusCode {
	c := gdconf.GetRandomTasks()
	if c == nil {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	if s.RandomTasks == nil {
		s.RandomTasks = &RandomTaskProgress{Version: 1, Days: map[string]*RandomTaskDay{}, Totals: map[uint32]*RandomTaskTotal{}}
	}
	if s.RandomTasks.Version != 1 {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	if s.RandomTasks.Days == nil {
		s.RandomTasks.Days = map[string]*RandomTaskDay{}
	}
	if s.RandomTasks.Totals == nil {
		s.RandomTasks.Totals = map[uint32]*RandomTaskTotal{}
	}
	if s.RandomTaskDayAt(now) != nil {
		return 1
	}
	if len(s.RandomTasks.Days) >= 4000 {
		return proto.StatusCode_StatusCode_SysErr
	}
	key := RandomTaskDayKey(now)
	type choice struct {
		id   uint32
		hash [32]byte
	}
	var candidates []choice
	for id, d := range c.Tasks {
		if (d.Kind == 3 || d.Kind == 104) && len(d.Params) == 1 && !s.CanEnterScene(uint32(d.Params[0])) {
			continue
		}
		candidates = append(candidates, choice{id, sha256.Sum256([]byte(fmt.Sprintf("wish-tasks-v1/%s/%d/%d", key, s.UserId, id)))})
	}
	sort.Slice(candidates, func(i, j int) bool {
		return hex.EncodeToString(candidates[i].hash[:]) < hex.EncodeToString(candidates[j].hash[:])
	})
	day := &RandomTaskDay{Tasks: map[uint32]uint32{}, Quests: map[uint32]*proto.Quest{}, Claims: map[uint32]bool{}, Receipts: map[string]RandomExchangeReceipt{}}
	kinds := map[int32]bool{}
	for _, v := range candidates {
		d := c.Tasks[v.id]
		if kinds[d.Kind] {
			continue
		}
		kinds[d.Kind] = true
		id := v.id
		total := s.RandomTasks.Totals[id]
		if total == nil {
			total = &RandomTaskTotal{}
			if s.Progress != nil && s.Progress.Quest != nil {
				for _, old := range s.Progress.Quest.Quests {
					if old != nil && old.QuestId == id && old.ActivityId == 0 {
						total.Complete = max(total.Complete, old.CompleteCount)
						total.Claimed = max(total.Claimed, old.BonusTimes)
					}
				}
			}
			s.RandomTasks.Totals[id] = total
		}
		day.Tasks[uint32(len(day.Tasks)+1)] = id
		day.Quests[id] = &proto.Quest{QuestId: id, Status: 1, CompleteCount: total.Complete, BonusTimes: total.Claimed, Conditions: []*proto.Condition{{ConditionId: d.ConditionID, Status: 1}}}
		if len(day.Tasks) == 4 {
			break
		}
	}
	if len(day.Tasks) != 4 {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	s.RandomTasks.Days[key] = day
	return 1
}

// Only real successful server-side events enter here. It does not inspect
// inventory/source counts to manufacture a new-day completion.
func (s *Player) RecordRandomTaskEventAt(kind int32, param uint32, n uint64, now time.Time) {
	day, c := s.RandomTaskDayAt(now), gdconf.GetRandomTasks()
	if day == nil || c == nil || n == 0 {
		return
	}
	for id, q := range day.Quests {
		d, ok := c.Tasks[id]
		if !ok || q == nil || q.Status != 1 || d.Kind != kind || len(q.Conditions) != 1 || len(d.Params) == 1 && uint32(d.Params[0]) != param {
			continue
		}
		r := q.Conditions[0]
		if r.ConditionId != d.ConditionID || r.Status != 1 {
			continue
		}
		if t := s.RandomTasks.Totals[id]; t == nil || t.Complete == math.MaxUint32 {
			continue
		}
		next := min(uint64(d.Target), uint64(r.Progress)+min(n, uint64(math.MaxUint32)))
		r.Progress = uint32(next)
		if r.Progress == d.Target {
			total := s.RandomTasks.Totals[id]
			if total == nil || total.Complete == math.MaxUint32 {
				continue
			}
			total.Complete++
			q.CompleteCount = total.Complete
			q.Status, r.Status = 2, 2
			s.recordActivityCountersAt(int32(proto.EAchieveCondition_EAchieveCondition_FinishWishQuest), id, 1, now)
		}
	}
}
func (s *Player) RandomTaskQuestAt(id uint32, now time.Time) *proto.Quest {
	if d := s.RandomTaskDayAt(now); d != nil {
		if q := d.Quests[id]; q != nil {
			return pb.Clone(q).(*proto.Quest)
		}
	}
	return nil
}
func (s *Player) randomTaskQuestView(info *proto.QuestDetail, now time.Time) *proto.QuestDetail {
	d := s.RandomTaskDayAt(now)
	if d == nil {
		return info
	}
	seen := map[uint32]bool{}
	for i, q := range info.Quests {
		if q != nil && q.QuestId != 0 && q.ActivityId == 0 {
			if row := d.Quests[q.QuestId]; row != nil {
				info.Quests[i] = pb.Clone(row).(*proto.Quest)
				seen[q.QuestId] = true
			} else if cfg := gdconf.GetQuestInfos()[q.QuestId]; cfg != nil && cfg.Config.NewType == 7 {
				info.Quests[i] = inactiveRandomTask(q)
				if total := s.RandomTasks.Totals[q.QuestId]; total != nil {
					info.Quests[i].CompleteCount = max(info.Quests[i].CompleteCount, total.Complete)
					info.Quests[i].BonusTimes = max(info.Quests[i].BonusTimes, total.Claimed)
				}
			}
		}
	}
	for slot := uint32(1); slot <= 4; slot++ {
		id := d.Tasks[slot]
		if !seen[id] && d.Quests[id] != nil {
			info.Quests = append(info.Quests, pb.Clone(d.Quests[id]).(*proto.Quest))
		}
	}
	return info
}

func inactiveRandomTask(q *proto.Quest) *proto.Quest {
	row := pb.Clone(q).(*proto.Quest)
	if row.Status == 1 || row.Status == 2 {
		row.Status = 0
		for _, c := range row.Conditions {
			if c != nil && (c.Status == 1 || c.Status == 2) {
				c.Status = 0
			}
		}
	}
	return row
}

// ClaimTypeQuestReward iterates the client's entire quest dictionary. Clear
// yesterday's active/pending rows too, before replacing the four-slot list;
// otherwise its one-click button can submit stale quests after midnight.
func (s *Player) RandomTaskProjectionAt(now time.Time) []*proto.Quest {
	var out []*proto.Quest
	seen := map[uint32]bool{}
	for _, q := range s.GetQuestDetailAt(now).Quests {
		if q == nil || q.ActivityId != 0 || q.QuestId == 0 {
			continue
		}
		cfg := gdconf.GetQuestInfos()[q.QuestId]
		if cfg != nil && cfg.Config.NewType == 7 {
			out = append(out, q)
			seen[q.QuestId] = true
		}
	}
	if s.RandomTasks == nil {
		return out
	}
	latest := map[uint32]string{}
	rows := map[uint32]*proto.Quest{}
	for key, day := range s.RandomTasks.Days {
		if day == nil || key >= RandomTaskDayKey(now) {
			continue
		}
		for id, q := range day.Quests {
			if q != nil && !seen[id] && key > latest[id] {
				latest[id] = key
				rows[id] = q
			}
		}
	}
	var ids []uint32
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		out = append(out, inactiveRandomTask(rows[id]))
	}
	return out
}

// The selected menu treats a positive ExchangeTimesLeft as immediately
// claimable and forces its moon meter full. Keep the local21-row daily limit
// separate; expose only sequential stages affordable with current Item124.
func (s *Player) RandomTaskAffordableAt(now time.Time) uint32 {
	d, c := s.RandomTaskDayAt(now), gdconf.GetRandomTasks()
	if d == nil || c == nil || d.Converted >= uint32(len(c.Exchange)) {
		return 0
	}
	balance := s.randomFragmentBalance()
	if balance <= 0 {
		return 0
	}
	count := uint32(0)
	for i := d.Converted; i < uint32(len(c.Exchange)); i++ {
		row := c.Exchange[i]
		if row == nil || row.CostItemID != 124 || row.CostItemNum <= 0 || balance < int64(row.CostItemNum) {
			break
		}
		balance -= int64(row.CostItemNum)
		count++
	}
	return count
}
func (s *Player) randomFragmentBalance() int64 {
	if s.Item == nil {
		return 0
	}
	if item := s.Item.ItemBaseInfo[124]; item != nil {
		return item.Num
	}
	return 0
}

func (s *Player) RandomTaskMainAt(now time.Time) *proto.PlayerDailyTask {
	d, c := s.RandomTaskDayAt(now), gdconf.GetRandomTasks()
	if d == nil || c == nil {
		return &proto.PlayerDailyTask{Tasks: map[uint32]uint32{}}
	}
	return &proto.PlayerDailyTask{Tasks: cloneRandomSlots(d.Tasks), TodayConverted: d.Converted, ExchangeTimesLeft: s.RandomTaskAffordableAt(now)}
}
func cloneRandomSlots(in map[uint32]uint32) map[uint32]uint32 {
	out := map[uint32]uint32{}
	for k, v := range in {
		out[k] = v
	}
	return out
}
func (s *Player) RandomTaskNoticeAt(now time.Time) *proto.DailyTaskUpdateNotice {
	m := s.RandomTaskMainAt(now)
	// The selected original consumer ignores field5. It first treats a positive
	// field4 as ready/full, otherwise uses Item124 / next configured cost.
	return &proto.DailyTaskUpdateNotice{Status: 1, Tasks: m.Tasks, TodayConverted: m.TodayConverted, ExchangeTimesLeft: m.ExchangeTimesLeft}
}
func (s *Player) RandomTaskDigestAt(now time.Time) string {
	raw, _ := json.Marshal(struct {
		Day        *RandomTaskDay
		Fragments  int64
		Affordable uint32
	}{s.RandomTaskDayAt(now), s.randomFragmentBalance(), s.RandomTaskAffordableAt(now)})
	sum := sha256.Sum256(raw)
	return RandomTaskDayKey(now) + ":" + hex.EncodeToString(sum[:])
}

// The table's price ladder and Global MoonStone_ChangeReward form the local
// settlement rule. No archived counter, UI completion or free credit is used.
func (s *Player) ExchangeRandomFragmentsAt(now time.Time, all bool, receipt string) (*proto.DailyTaskExchangeRsp, []*proto.ItemDetail) {
	rsp := &proto.DailyTaskExchangeRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if receipt == "" || len(receipt) > 256 {
		return rsp, nil
	}
	if s.RandomTasks != nil {
		for _, day := range s.RandomTasks.Days {
			if day == nil {
				continue
			}
			if old, ok := day.Receipts[receipt]; ok {
				if old.All == all && pb.Unmarshal(old.Response, rsp) == nil {
					return rsp, nil
				}
				rsp.Status = proto.StatusCode_StatusCode_BadReq
				return rsp, nil
			}
		}
	}
	var notices []*proto.ItemDetail
	_, notices, code := s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if code := p.ActivateRandomTasksAt(now); code != 1 {
			return nil, nil, code
		}
		day, c := p.RandomTaskDayAt(now), gdconf.GetRandomTasks()
		limit := uint32(len(c.Exchange))
		if day.Converted >= limit {
			return nil, nil, proto.StatusCode_StatusCode_GamePlayRewardLimit
		}
		balance := p.GetItemModel().GetItemBaseInfo(124)
		if balance == nil || balance.Num < 0 {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		remaining, cost, count := balance.Num, int64(0), uint32(0)
		for i := day.Converted; i < limit; i++ {
			row := c.Exchange[i]
			if remaining < int64(row.CostItemNum) {
				break
			}
			remaining -= int64(row.CostItemNum)
			cost += int64(row.CostItemNum)
			count++
			if !all {
				break
			}
		}
		if count == 0 {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		items, delta, code := p.ActivityTransaction(map[uint32]int64{124: cost}, []gdconf.ActivityReward{{ItemID: 125, ItemNum: int64(count)}}, func(q *Player) proto.StatusCode {
			d := q.RandomTaskDayAt(now)
			d.Converted += count
			return 1
		})
		if code != 1 {
			return nil, nil, code
		}
		day = p.RandomTaskDayAt(now)
		value := &proto.DailyTaskExchangeRsp{Status: 1, Rewards: items, TodayConverted: day.Converted, ExchangeTimesLeft: p.RandomTaskAffordableAt(now)}
		raw, err := pb.Marshal(value)
		if err != nil {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		if day.Receipts == nil {
			day.Receipts = map[string]RandomExchangeReceipt{}
		}
		day.Receipts[receipt] = RandomExchangeReceipt{All: all, Response: raw}
		rsp = value
		return items, delta, 1
	})
	rsp.Status = code
	if rsp.Status != 1 {
		rsp.Rewards = nil
		current := s.RandomTaskMainAt(now)
		rsp.TodayConverted, rsp.ExchangeTimesLeft = current.TodayConverted, current.ExchangeTimesLeft
	}
	return rsp, notices
}

// Rollover inspects the most recent dated local round. Imported lifetime counters
// have no dated entitlement. The rollover and today's slots are one commit.
func (s *Player) RolloverRandomTasks(now time.Time, resolve func(uint32) ([]gdconf.ActivityReward, bool)) (*db.OFMail, proto.StatusCode) {
	today := RandomTaskDayKey(now)
	if s.RandomTaskDayAt(now) != nil && s.RandomTasks.ReviewedDay == today {
		return nil, 1
	}
	previous := ""
	if s.RandomTasks != nil {
		for day := range s.RandomTasks.Days {
			if day < today && day > previous {
				previous = day
			}
		}
	}
	var totals = map[uint32]int64{}
	var mail *db.OFMail
	_, _, status := s.rewardSnapshotWithCommit(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if code := p.ActivateRandomTasksAt(now); code != 1 {
			return nil, nil, code
		}
		prev := p.RandomTasks.Days[previous]
		if prev != nil {
			cfg := gdconf.GetRandomTasks()
			for _, id := range prev.Tasks {
				q := prev.Quests[id]
				d, ok := cfg.Tasks[id]
				if !ok || q == nil || prev.Claims[id] || q.Status != 2 || len(q.Conditions) != 1 {
					continue
				}
				c := q.Conditions[0]
				if c == nil || c.Status != 2 || c.ConditionId != d.ConditionID || c.Progress < d.Target {
					continue
				}
				rewards, ok := resolve(d.RewardID)
				if !ok || len(rewards) == 0 {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				for _, award := range rewards {
					if award.ItemNum <= 0 || award.ItemNum > 1000000-totals[award.ItemID] {
						return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
					}
					totals[award.ItemID] += award.ItemNum
				}
				total := p.RandomTasks.Totals[id]
				if total == nil || total.Claimed == math.MaxUint32 {
					return nil, nil, proto.StatusCode_StatusCode_SysErr
				}
				total.Claimed++
				q.Status = 3
				q.BonusTimes = total.Claimed
				c.Status = 3
				if prev.Claims == nil {
					prev.Claims = map[uint32]bool{}
				}
				prev.Claims[id] = true
				if current := p.RandomTaskDayAt(now).Quests[id]; current != nil {
					current.BonusTimes = total.Claimed
				}
			}
		}
		p.RandomTasks.ReviewedDay = today
		return nil, nil, 1
	}, true, func(_, after []byte) error {
		if len(totals) == 0 {
			return db.CommitRewardSnapshot(s.UserId, after, nil)
		}
		var awards []db.MailAward
		for _, id := range slices.Sorted(maps.Keys(totals)) {
			awards = append(awards, db.MailAward{ItemID: id, Num: totals[id]})
		}
		var err error
		mail, err = db.CommitWishRollover(s.UserId, previous, awards, after, now)
		return err
	})
	return mail, status
}
