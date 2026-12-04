package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"sort"
	"strconv"
	"time"
)

type IntervalMemberState struct {
	Joined  int64 `json:"joined"`
	Claimed bool  `json:"claimed,omitempty"`
}
type IntervalState struct {
	ID                                uint32 `json:"id"`
	Created, Started, Finish, Expires int64
	OwnerClaimed                      bool                            `json:"ownerClaimed,omitempty"`
	Members                           map[uint32]*IntervalMemberState `json:"members,omitempty"`
	RewardCandidates                  []uint32                        `json:"rewardCandidates"`
}

func (s *Player) CurrentIntervalState() *IntervalState {
	current := s.Intervals[s.CurrentInterval]
	if current != nil && current.Started > 0 && !current.OwnerClaimed {
		return current
	}
	// Older saves may have replaced an unpaid expedition at discovery expiry.
	var pending *IntervalState
	for _, row := range s.Intervals {
		if row != nil && row.Started >= row.Created && row.Created > 0 && row.Started < row.Expires && row.Finish >= row.Started && !row.OwnerClaimed && (pending == nil || row.Created < pending.Created) {
			pending = row
		}
	}
	if pending != nil {
		return pending
	}
	return current
}
func (s *Player) IntervalStateByParam(param string) *IntervalState {
	if param == "" {
		return s.CurrentIntervalState()
	}
	return s.Intervals[param]
}
func (s *Player) discoverInterval(rewards []uint32, now time.Time) {
	if old := s.CurrentIntervalState(); old != nil && !old.OwnerClaimed && (old.Started > 0 || now.UnixMilli() < old.Expires) {
		return
	}
	c := gdconf.GetExploreCatalog()
	if c == nil || len(c.Intervals) == 0 || len(rewards) == 0 {
		return
	}
	ids := []uint32{}
	for id, r := range c.Intervals {
		if r.RetentionTime > 0 && r.RetentionTime <= 30*86400 && r.Time > 0 && r.Time <= 30*86400 && r.NeedItemID > 0 && r.CaptainCount > 0 && r.MemberCount > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	id := ids[rand.IntN(len(ids))]
	r := c.Intervals[id]
	created := now.UnixMilli()
	if s.Intervals == nil {
		s.Intervals = map[string]*IntervalState{}
	}
	for s.Intervals[strconv.FormatInt(created, 10)] != nil {
		created++
	}
	k := strconv.FormatInt(created, 10)
	s.Intervals[k] = &IntervalState{ID: id, Created: created, Expires: created + r.RetentionTime*1000, RewardCandidates: append([]uint32{}, rewards...), Members: map[uint32]*IntervalMemberState{}}
	s.CurrentInterval = k
}
func (s *Player) intervalDefinition(row *IntervalState, now time.Time) (gdconf.ExploreIntervalDefinition, bool) {
	c := gdconf.GetExploreCatalog()
	if c == nil || row == nil || row.Created <= 0 || row.Expires <= row.Created || now.UnixMilli() < row.Created || (row.Started == 0 && now.UnixMilli() >= row.Expires) || (row.Started != 0 && (row.Started < row.Created || row.Started >= row.Expires || row.Finish < row.Started)) {
		return gdconf.ExploreIntervalDefinition{}, false
	}
	r, ok := c.Intervals[row.ID]
	return r, ok && r.Time > 0 && r.Time <= 30*86400 && len(row.RewardCandidates) > 0
}
func (s *Player) IntervalStartAt(now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		row := p.CurrentIntervalState()
		r, ok := p.intervalDefinition(row, now)
		if !ok || row.Started > 0 || row.OwnerClaimed || r.NeedItemID == 0 || r.CaptainCount <= 0 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		return p.ActivityTransaction(map[uint32]int64{r.NeedItemID: r.CaptainCount}, nil, func(p *Player) proto.StatusCode {
			v := p.CurrentIntervalState()
			v.Started = now.UnixMilli()
			v.Finish = now.UnixMilli() + r.Time*1000
			return 1
		})
	})
}
func (s *Player) IntervalQuickAt(now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		row := p.CurrentIntervalState()
		r, ok := p.intervalDefinition(row, now)
		if !ok || row.Started == 0 || row.Finish <= now.UnixMilli() || r.QuickNeedItem == 0 || r.QuickNeedItemCount <= 0 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		minutes := (row.Finish - now.UnixMilli() + 59999) / 60000
		if minutes > 1000000 || r.QuickNeedItemCount > 1000000 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		return p.ActivityTransaction(map[uint32]int64{r.QuickNeedItem: minutes * r.QuickNeedItemCount}, nil, func(p *Player) proto.StatusCode { p.CurrentIntervalState().Finish = now.UnixMilli(); return 1 })
	})
}
func intervalGrants(row *IntervalState) ([]gdconf.ActivityReward, bool) {
	if row == nil {
		return nil, false
	}
	// Old RewardCandidates remains archive data. It cannot choose the
	// payout for this independently configured interval tier.
	catalog := gdconf.GetExploreRewardCatalog()
	if catalog == nil {
		return nil, false
	}
	return rollExploreTier(catalog.Interval[row.ID])
}
func (s *Player) IntervalOwnerRewardAt(param string, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		row := p.IntervalStateByParam(param)
		_, ok := p.intervalDefinition(row, now)
		if !ok || row.Started == 0 || row.Finish > now.UnixMilli() {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if row.OwnerClaimed {
			return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
		}
		grants, ok := intervalGrants(row)
		if !ok {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		key := strconv.FormatInt(row.Created, 10)
		return p.ActivityTransaction(nil, grants, func(p *Player) proto.StatusCode { p.Intervals[key].OwnerClaimed = true; return 1 })
	})
}
func (s *Player) IntervalJoinAt(owner *Player, param string, now time.Time) (changed []*proto.ItemDetail, status proto.StatusCode) {
	if param == "" {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	status = s.AtomicPlayerPair(owner, func(member, captain *Player) proto.StatusCode {
		row := captain.Intervals[param]
		r, ok := captain.intervalDefinition(row, now)
		if !ok || row.Started == 0 || row.Finish <= now.UnixMilli() || row.OwnerClaimed || len(row.Members) >= 16 {
			return proto.StatusCode_StatusCode_BadReq
		}
		if row.Members[member.UserId] != nil {
			return proto.StatusCode_StatusCode_AlreadyGotReward
		}
		if r.MemberCount <= 0 || r.NeedItemID == 0 {
			return proto.StatusCode_StatusCode_CfgNotFound
		}
		_, delta, code := member.ActivityTransaction(map[uint32]int64{r.NeedItemID: r.MemberCount}, nil, nil)
		if code != 1 {
			return code
		}
		changed = delta
		if row.Members == nil {
			row.Members = map[uint32]*IntervalMemberState{}
		}
		row.Members[member.UserId] = &IntervalMemberState{Joined: now.UnixMilli()}
		// The table omits a unit for ReduceTime. Local rule: each new helper
		// shortens the original duration by its configured percentage once.
		value := GiftGlobalLimit("Explore_InterVal_ReduceTime", 10)
		reduction := r.Time * 1000 * int64(min(value, 100)) / 100
		if gdconf.GetGameplayRules().IntervalAssistMode == "fixed_minutes" {
			reduction = int64(value) * 60000
		}
		row.Finish = max(now.UnixMilli(), row.Finish-reduction)
		return 1
	})
	if status != 1 {
		return nil, status
	}
	return changed, status
}
func (s *Player) IntervalMemberRewardAt(owner *Player, param string, now time.Time) (items, changed []*proto.ItemDetail, status proto.StatusCode) {
	if param == "" {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	status = s.AtomicPlayerPair(owner, func(member, captain *Player) proto.StatusCode {
		row := captain.Intervals[param]
		_, ok := captain.intervalDefinition(row, now)
		if !ok || row.Started == 0 || row.Finish > now.UnixMilli() || row.Members[member.UserId] == nil {
			return proto.StatusCode_StatusCode_BadReq
		}
		if row.Members[member.UserId].Claimed {
			return proto.StatusCode_StatusCode_AlreadyGotReward
		}
		grants, ok := intervalGrants(row)
		if !ok {
			return proto.StatusCode_StatusCode_CfgNotFound
		}
		var code proto.StatusCode
		items, changed, code = member.ActivityTransaction(nil, grants, nil)
		if code != 1 {
			return code
		}
		row.Members[member.UserId].Claimed = true
		return 1
	})
	if status != 1 {
		return nil, nil, status
	}
	return items, changed, status
}
