package game

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	randv2 "math/rand/v2"
	"slices"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

type miniRoom struct {
	Key                      string
	Host, Owner              uint32
	Created, Start, End      int64
	SettleAt                 int64
	Paid, Started, Settled   bool
	Geometry                 gdconf.MPGeometry
	Roster                   map[uint32]uint32
	Ready, Abandoned, Exited map[uint32]bool
	Destroyed                map[int32]uint32
	Shown                    map[int32]bool
	Entered                  map[uint32]int32
	Goals                    map[uint32]bool
	Finished                 map[uint32]int64
	Notices                  map[uint32]*proto.MPPlayRoomSettlementNotice
}

func (g *Game) mpRoomInfo(t *miniTeam, id uint32) *proto.MPPlayRoomInfo {
	r := t.Room
	if r == nil || r.Exited[id] {
		return nil
	}
	v := &proto.MPPlayRoomInfo{IsReady: r.Paid, GameStartTime: r.Start}
	if r.Geometry.PlayMode == 1 {
		v.DestroyObject = &proto.MPPlayRoomInfoDestroyObject{}
		for _, n := range r.Geometry.Objects {
			if r.Destroyed[n+1] == 0 {
				v.DestroyObject.RemainObjectList = append(v.DestroyObject.RemainObjectList, n+1)
			}
		}
	} else {
		v.MagicPlatform = &proto.MPPlayRoomInfoMagicPlatform{}
		for id, show := range r.Shown {
			if show {
				v.MagicPlatform.ShowPlatformList = append(v.MagicPlatform.ShowPlatformList, id)
			}
		}
		slices.Sort(v.MagicPlatform.ShowPlatformList)
		for id := range r.Finished {
			v.MagicPlatform.FinishedPlayerList = append(v.MagicPlatform.FinishedPlayerList, id)
		}
		slices.Sort(v.MagicPlatform.FinishedPlayerList)
	}
	return v
}
func (g *Game) MPGameStart(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.MPGameStartRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	t := g.mpTeam(s)
	if t == nil || t.Leader != s.UserId || !g.mpCanStart(t) {
		return
	}
	c := gdconf.GetMultiplayer()
	ids := []uint32{}
	for id, row := range c.Geometry {
		if row.SubModeID == t.Mode.SubModeId {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	geom := c.Geometry[ids[randv2.IntN(len(ids))]]
	var token [16]byte
	if _, e := rand.Read(token[:]); e != nil {
		return
	}
	r := &miniRoom{Key: hex.EncodeToString(token[:]), Host: s.UserId, Owner: s.UserId, Created: time.Now().UnixMilli(), Geometry: geom, Roster: map[uint32]uint32{}, Ready: map[uint32]bool{}, Abandoned: map[uint32]bool{}, Exited: map[uint32]bool{}, Destroyed: map[int32]uint32{}, Shown: map[int32]bool{}, Entered: map[uint32]int32{}, Goals: map[uint32]bool{}, Finished: map[uint32]int64{}, Notices: map[uint32]*proto.MPPlayRoomSettlementNotice{}}
	for id, cid := range t.Members {
		r.Roster[id] = cid
	}
	for _, n := range geom.Objects {
		r.Shown[n+1] = true
	}
	t.Mode.GameplayId = geom.GameplayID
	t.Room = r
	t.Beacon.Status = 4
	g.mpBroadcast(t, &proto.MPRoomEnterNotice{Status: 1, RoomInfo: g.mpRoomInfo(t, s.UserId), GameModeInfo: pb.Clone(t.Mode).(*proto.MPGameModeInfo)})
	g.send(s, 0, &proto.MPRoomAssignHostNotice{Status: 1, RoomId: t.ID})
	rsp.Status = 1
	rsp.TeamId = t.ID
	g.mpPublish()
}
func (g *Game) MPPlayRoomReady(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPPlayRoomReadyReq)
	rsp := &proto.MPPlayRoomReadyRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	t := g.mpTeam(s)
	if t == nil || t.Room == nil || t.Room.Settled || !g.mpSame(s, t) {
		return
	}
	r := t.Room
	if r.Abandoned[s.UserId] || r.Exited[s.UserId] {
		return
	}
	if r.Paid {
		rsp.Status = 1
		g.send(s, 0, &proto.MPPlayRoomEventNotice{Status: 1, Events: []*proto.MPPlayRoomEvent{{EventType: 2, GameStartTime: r.Start, PlayMode: r.Geometry.PlayMode}}})
		return
	}
	r.Ready[s.UserId] = req.Ready
	if !req.Ready {
		rsp.Status = 1
		return
	}
	for id := range r.Roster {
		if r.Abandoned[id] || !r.Ready[id] {
			rsp.Status = 1
			return
		}
	}
	owner := g.GetUser(r.Owner)
	if owner == nil {
		return
	}
	cfg := gdconf.GetMultiplayer().Modes[t.Mode.ModeId][t.Mode.SubModeId]
	ids := []uint32{}
	for id := range r.Roster {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	players := []*model.Player{}
	for _, id := range ids {
		p := g.GetUser(id)
		if p == nil || !g.mpSame(p, t) {
			return
		}
		players = append(players, p)
	}
	changed := map[uint32][]*proto.ItemDetail{}
	tools := map[uint32]uint32{}
	code := model.AtomicPlayers(players, func(shadows []*model.Player) proto.StatusCode {
		for _, p := range shadows {
			if p.UserId == r.Owner {
				_, delta, status := p.ActivityTransaction(map[uint32]int64{uint32(cfg.RoomCost[0]): cfg.RoomCost[1]}, nil, func(q *model.Player) proto.StatusCode { return 1 })
				if status != 1 {
					return status
				}
				changed[p.UserId] = append(changed[p.UserId], delta...)
			}
			instance, delta, status := p.EnsureMPWeapon(r.Roster[p.UserId], r.Geometry.PlayMode)
			if status != 1 {
				return status
			}
			tools[p.UserId] = instance
			changed[p.UserId] = append(changed[p.UserId], delta...)
		}
		return 1
	})
	rsp.Status = code
	if code != 1 {
		return
	}
	now := time.Now()
	r.Paid = true
	r.Started = true
	r.Start = now.Add(3 * time.Second).UnixMilli()
	r.End = r.Start + r.Geometry.Duration*1000
	for _, p := range players {
		g.notifyCommittedRewards(p, changed[p.UserId])
		g.send(p, 0, &proto.MPGameWeaponUpdateNotice{Status: 1, InstanceId: tools[p.UserId]})
	}
	g.mpBroadcast(t, &proto.MPPlayRoomEventNotice{Status: 1, Events: []*proto.MPPlayRoomEvent{{EventType: 1, Time: r.Geometry.Duration, PlayMode: r.Geometry.PlayMode}, {EventType: 2, GameStartTime: r.Start, PlayMode: r.Geometry.PlayMode}}})
}
func mpObject(r *miniRoom, id int32) bool {
	for _, v := range r.Geometry.Objects {
		if id == v+1 {
			return true
		}
	}
	return false
}
func mpCloneRoom(r *miniRoom) *miniRoom {
	raw, _ := json.Marshal(r)
	q := &miniRoom{}
	json.Unmarshal(raw, q)
	return q
}
func (g *Game) MPPlayRoomEvent(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPPlayRoomEventReq)
	rsp := &proto.MPPlayRoomEventRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	t := g.mpTeam(s)
	if t == nil || t.Room == nil || len(req.Events) == 0 || len(req.Events) > 64 {
		return
	}
	r := t.Room
	now := time.Now()
	if !r.Paid || r.Abandoned[s.UserId] || r.Exited[s.UserId] || !g.mpSame(s, t) {
		return
	}
	if r.Settled {
		rsp.Status = 1
		if v := r.Notices[s.UserId]; v != nil {
			g.send(s, 0, v)
		}
		return
	}
	if now.UnixMilli() < r.Start {
		return
	}
	q := mpCloneRoom(r)
	out := []*proto.MPPlayRoomEvent{}
	for _, e := range req.Events {
		if e == nil || e.PlayerId != 0 && e.PlayerId != s.UserId || e.PlayMode != 0 && e.PlayMode != r.Geometry.PlayMode || e.GameStartTime != 0 && e.GameStartTime != r.Start {
			return
		}
		ev := &proto.MPPlayRoomEvent{EventType: e.EventType, Id: e.Id, Time: now.UnixMilli(), PlayerId: s.UserId, PlayMode: r.Geometry.PlayMode, GameStartTime: r.Start}
		switch e.EventType {
		case 4:
			if q.Geometry.PlayMode != 1 || !mpObject(q, e.Id) {
				return
			}
			if q.Destroyed[e.Id] != 0 {
				continue
			}
			q.Destroyed[e.Id] = s.UserId
			ev.Count = uint32(len(q.Geometry.Objects) - len(q.Destroyed))
		case 5, 6:
			if q.Geometry.PlayMode != 2 || !mpObject(q, e.Id) {
				return
			}
			if e.EventType == 5 {
				q.Entered[s.UserId] = e.Id
			} else {
				delete(q.Entered, s.UserId)
			}
		case 7:
			if q.Geometry.PlayMode != 2 || !mpObject(q, e.Id) || !q.Shown[e.Id] {
				return
			}
			if q.Finished[s.UserId] != 0 {
				continue
			}
			q.Goals[s.UserId] = true
			q.Finished[s.UserId] = max(int64(1), now.UnixMilli()-q.Start)
			ev.EventType = 3
			ev.Time = q.Finished[s.UserId]
		case 8:
			if q.Geometry.PlayMode != 2 || !mpObject(q, e.Id) {
				return
			}
			continue
		case 9, 10, 11:
			if q.Geometry.PlayMode != 2 || s.UserId != q.Host || !mpObject(q, e.Id) {
				return
			}
			if e.EventType == 9 {
				q.Shown[e.Id] = true
			}
			if e.EventType == 10 {
				q.Shown[e.Id] = false
			}
		case 3:
			if q.Geometry.PlayMode == 2 && q.Goals[s.UserId] {
				if q.Finished[s.UserId] != 0 {
					continue
				}
				q.Finished[s.UserId] = max(int64(1), now.UnixMilli()-q.Start)
				ev.Time = q.Finished[s.UserId]
			} else if now.UnixMilli() >= q.End && s.UserId == q.Host {
				continue
			} else {
				return
			}
		default:
			return
		}
		out = append(out, ev)
	}
	t.Room = q
	r = q
	if !r.Started {
		r.Started = true
		g.mpBroadcast(t, &proto.MPPlayRoomEventNotice{Status: 1, Events: []*proto.MPPlayRoomEvent{{EventType: 2, GameStartTime: r.Start, PlayMode: r.Geometry.PlayMode}}})
	}
	if len(out) > 0 {
		g.mpBroadcast(t, &proto.MPPlayRoomEventNotice{Status: 1, Events: out})
	}
	rsp.Status = 1
	all := r.Geometry.PlayMode == 1 && len(r.Destroyed) == len(r.Geometry.Objects)
	if r.Geometry.PlayMode == 2 {
		all = true
		for id := range r.Roster {
			if !r.Abandoned[id] && r.Finished[id] == 0 {
				all = false
			}
		}
	}
	if all || now.UnixMilli() >= r.End {
		rsp.Status = g.mpSettle(t, now)
	}
}
func (g *Game) mpLoadParticipant(id uint32) *model.Player {
	if p := g.GetUser(id); p != nil {
		return p
	}
	if e := db.PersistAndWait(id, func() error { return nil }); e != nil {
		return nil
	}
	raw, e := db.ReadOFGameBin(id)
	if e != nil || len(raw) == 0 {
		return nil
	}
	p := &model.Player{UserId: id}
	if json.Unmarshal(raw, p) != nil || p.UserId != id {
		return nil
	}
	return p
}
func mpRank(r *miniRoom) *proto.MPPlayRoomRankInfo {
	rank := &proto.MPPlayRoomRankInfo{}
	var value uint32
	if r.Geometry.PlayMode == 1 {
		value = uint32(len(r.Destroyed))
		counts := map[uint32]uint32{}
		for _, id := range r.Destroyed {
			counts[id]++
		}
		for id := range r.Roster {
			rank.DestroyObject = append(rank.DestroyObject, &proto.MPPlayRoomRankDestroyObject{PlayerId: id, Count: counts[id]})
		}
		slices.SortFunc(rank.DestroyObject, func(a, b *proto.MPPlayRoomRankDestroyObject) int {
			if a.Count > b.Count {
				return -1
			}
			if a.Count < b.Count {
				return 1
			}
			if a.PlayerId < b.PlayerId {
				return -1
			}
			return 1
		})
	} else {
		value = uint32(len(r.Finished) * 100 / len(r.Roster))
		for id, n := range r.Finished {
			rank.MagicPlatform = append(rank.MagicPlatform, &proto.MPPlayRoomRankMagicPlatform{PlayerId: id, Time: n})
		}
		slices.SortFunc(rank.MagicPlatform, func(a, b *proto.MPPlayRoomRankMagicPlatform) int {
			if a.Time < b.Time {
				return -1
			}
			if a.Time > b.Time {
				return 1
			}
			if a.PlayerId < b.PlayerId {
				return -1
			}
			return 1
		})
	}
	for _, n := range r.Geometry.Thresholds {
		if value >= n {
			rank.Star++
		}
	}
	return rank
}
func (g *Game) mpSettle(t *miniTeam, now time.Time) proto.StatusCode {
	r := t.Room
	if r == nil || !r.Paid {
		return proto.StatusCode_StatusCode_BadReq
	}
	if r.Settled {
		return 1
	}
	if r.SettleAt == 0 {
		r.SettleAt = min(now.UnixMilli(), r.End)
	}
	economicTime := time.UnixMilli(r.SettleAt)
	ids := []uint32{}
	for id := range r.Roster {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	players := []*model.Player{}
	for _, id := range ids {
		p := g.mpLoadParticipant(id)
		if p == nil {
			return proto.StatusCode_StatusCode_SysErr
		}
		players = append(players, p)
	}
	rank := mpRank(r)
	rewards := map[uint32][]*proto.ItemDetail{}
	changed := map[uint32][]*proto.ItemDetail{}
	status := model.AtomicPlayers(players, func(q []*model.Player) proto.StatusCode {
		for _, p := range q {
			p.ClearMPWeapon(0)
			star := uint32(rank.Star)
			if r.Abandoned[p.UserId] {
				star = 0
			}
			a, b, c := p.MPSettle(r.Key, star, economicTime)
			if c != 1 {
				return c
			}
			rewards[p.UserId] = a
			changed[p.UserId] = b
		}
		return 1
	})
	if status != 1 {
		return status
	}
	r.Settled = true
	elapsed := max(int64(0), min(now.UnixMilli(), r.End)-r.Start)
	for _, p := range players {
		notice := &proto.MPPlayRoomSettlementNotice{Status: 1, Rank: pb.Clone(rank).(*proto.MPPlayRoomRankInfo), GameplayId: r.Geometry.GameplayID, PlayMode: r.Geometry.PlayMode, Rewards: rewards[p.UserId], TotalConsumeTime: elapsed}
		r.Notices[p.UserId] = notice
		if p.Online && !p.NetFreeze && !r.Exited[p.UserId] {
			g.send(p, 0, &proto.MPGameWeaponUpdateNotice{Status: 1, InstanceId: 0})
			g.notifyCommittedRewards(p, changed[p.UserId])
			g.send(p, 0, notice)
		}
	}
	clear(t.Ready)
	if t.Beacon != nil {
		t.Beacon.Status = 1
	}
	g.mpPublish()
	return 1
}
func (g *Game) mpTick(now time.Time) {
	for _, p := range g.userMap {
		g.ensureMPCoins(p, now)
	}
	if g.mp == nil {
		return
	}
	// Teleports and inactivity expiry are also departures, even if no explicit
	// room-exit packet arrived. Never keep a departed player eligible for reward.
	departed := []uint32{}
	for _, team := range g.mp.teams {
		for id := range team.Members {
			p := g.GetUser(id)
			if p == nil || !p.Online || p.NetFreeze || !g.mpSame(p, team) {
				departed = append(departed, id)
			}
		}
	}
	for _, id := range departed {
		g.mpRemove(id, false)
	}
	for id, t := range g.mp.teams {
		r := t.Room
		if r == nil {
			continue
		}
		if !r.Paid && now.UnixMilli()-r.Created > 10000 {
			g.mpBroadcast(t, &proto.MPRoomDismissNotice{Status: 1, TeamId: t.ID})
			t.Room = nil
			clear(t.Ready)
			if t.Beacon != nil {
				t.Beacon.Status = 1
			}
			g.mpPublish()
			continue
		}
		if r.Paid && !r.Settled {
			if now.UnixMilli() >= r.Start && !r.Started {
				r.Started = true
				g.mpBroadcast(t, &proto.MPPlayRoomEventNotice{Status: 1, Events: []*proto.MPPlayRoomEvent{{EventType: 2, GameStartTime: r.Start, PlayMode: r.Geometry.PlayMode}}})
			}
			if now.UnixMilli() >= r.End || len(t.Members) == 0 {
				g.mpSettle(t, now)
			}
		}
		if r.Settled && len(t.Members) == 0 {
			delete(g.mp.teams, id)
		}
	}
}
func (g *Game) MPPlayRoomExit(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.MPPlayRoomExitRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if t := g.mpTeam(s); t != nil && t.Room != nil {
		r := t.Room
		g.mpClearTool(s)
		r.Exited[s.UserId] = true
		if !r.Settled {
			r.Abandoned[s.UserId] = true
		}
		rsp.Status = 1
		rsp.TeamId = t.ID
		g.mpBroadcast(t, &proto.MPPlayRoomExitNotice{Status: 1, TeamId: t.ID, PlayerId: s.UserId})
		all := true
		for id := range r.Roster {
			if !r.Exited[id] && !r.Abandoned[id] {
				all = false
			}
		}
		if all && !r.Paid {
			t.Room = nil
			clear(t.Ready)
			if t.Beacon != nil {
				t.Beacon.Status = 1
			}
		} else if all && !r.Settled {
			g.mpSettle(t, time.Now())
		}
		g.mpChanged(t)
	}
}
func (g *Game) MPPlayRoomRewardInfo(s *model.Player, msg *alg.GameMsg) {
	g.ensureMPCoins(s, time.Now())
	day, week := s.MPRewardRemaining(time.Now())
	rsp := &proto.MPPlayRoomRewardInfoRsp{Status: 1, ScoreDayRemain: day, ScoreWeekRemain: week}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) BuyGameCoin(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BuyGameCoinReq)
	rsp := &proto.BuyGameCoinRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if old != nil {
			g.send(s, msg.PacketId, old)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	if !gdconf.MultiplayerGlobalsSupported() || req.BuyCount == 0 || req.BuyCount > 100 {
		return
	}
	rsp.Status = model.AtomicPlayers([]*model.Player{s}, func(players []*model.Player) proto.StatusCode {
		_, delta, code := players[0].ActivityTransaction(map[uint32]int64{102: int64(req.BuyCount) * 5}, []gdconf.ActivityReward{{ItemID: 117, ItemNum: int64(req.BuyCount)}}, func(q *model.Player) proto.StatusCode { return 1 })
		rsp.ItemDetails = delta
		return code
	})
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		g.notifyCommittedRewards(s, rsp.ItemDetails)
	} else {
		rsp.ItemDetails = nil
	}
}
