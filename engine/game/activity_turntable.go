package game

import (
	"crypto/rand"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math/big"
	"strconv"
	"time"
)

func drawTurntable(s *model.Player, c *gdconf.ActivityCatalog, r gdconf.ActivityDefinition, times uint32) ([]uint32, []*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if times == 0 || times > 100 {
		return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	cfg := c.Turntables[r.Template()]
	pool := c.TurntablePools[cfg.TurntablePoolID]
	state := s.ActivityPeriod(r.ID)
	discountAvailable := state.HasTurntableSingleDiscount()
	useDiscount := times == 1 && discountAvailable
	costID := cfg.CostItemID
	unitCost := cfg.OneNeedItemNum
	if useDiscount {
		global := gdconf.GetGlobalConfigConfigure("TurntableFirstOneNeed")
		if global == nil || len(global.Values) != 2 {
			return nil, nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		id, e1 := strconv.ParseUint(global.Values[0], 10, 32)
		quantity, e2 := strconv.ParseInt(global.Values[1], 10, 64)
		if e1 != nil || e2 != nil || id != 108 || quantity < 1 || quantity > 1000000 || quantity != cfg.FirstOneNeedItemNum {
			return nil, nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		costID, unitCost = uint32(id), quantity
	}
	used := turntableUsed(state, pool)
	slots := []gdconf.TurntableSlot{}
	// Only the restored 7024 pool has this audited finite-stock rule here.
	zongyi := r.ID == 260514013 && r.Template() == 7024 && c.ResourceProblem(r) == ""
	allThemes := func() bool {
		if !zongyi {
			return false
		}
		for _, slot := range pool.TurntablePoolItem {
			if slot.IsSpecial && used[slot.Index] < uint32(slot.LimitNum) {
				return false
			}
		}
		return true
	}
	complete := allThemes()
	cost := int64(0)
	for i := uint32(0); i < times && !complete; i++ {
		weight := int64(0)
		for _, slot := range pool.TurntablePoolItem {
			if slot.Weight > 0 && (slot.LimitNum <= 0 || used[slot.Index] < uint32(slot.LimitNum)) {
				weight += slot.Weight
			}
		}
		if weight <= 0 {
			break
		}
		pick, err := rand.Int(rand.Reader, big.NewInt(weight))
		if err != nil {
			return nil, nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		n := pick.Int64()
		for _, slot := range pool.TurntablePoolItem {
			if slot.Weight <= 0 || (slot.LimitNum > 0 && used[slot.Index] >= uint32(slot.LimitNum)) {
				continue
			}
			n -= slot.Weight
			if n < 0 {
				slots = append(slots, slot)
				used[slot.Index]++
				break
			}
		}
		charge := unitCost
		if charge <= 0 || charge > 1000000 {
			return nil, nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		cost += charge
		complete = allThemes()
	}
	if complete {
		// Add the remaining stock exactly once in the same transaction.
		// None of the free items or unused draws increase the debit.
		for _, slot := range pool.TurntablePoolItem {
			for used[slot.Index] < uint32(slot.LimitNum) {
				slots = append(slots, slot)
				used[slot.Index]++
			}
		}
	}
	if len(slots) == 0 {
		return nil, nil, nil, proto.StatusCode_StatusCode_TurntableNoRewardRemain
	}
	// Never silently charge a truncated batch. The UI must request the remaining amount.
	if !complete && len(slots) != int(times) {
		return nil, nil, nil, proto.StatusCode_StatusCode_TurntableNoRewardRemain
	}
	rewards := []gdconf.ActivityReward{}
	indexes := []uint32{}
	for _, slot := range slots {
		rewards = append(rewards, gdconf.ActivityReward{ItemID: slot.ItemID, ItemNum: slot.ItemNum})
		indexes = append(indexes, slot.Index)
	}
	costs := map[uint32]int64{costID: cost}
	if complete && cost == 0 {
		// A legacy save may already own all three themes but lack the gift.
		costs = nil
		useDiscount = false
	}
	items, changed, status := s.ActivityTransaction(costs, rewards, func(p *model.Player) proto.StatusCode {
		record := p.ActivityPeriod(r.ID)
		record.TurntableUsed = used
		remainingDiscount := discountAvailable && !useDiscount
		record.TurntableSingleDiscount = &remainingDiscount
		if useDiscount {
			record.TurntableStarted = true
		}
		for _, slot := range slots {
			record.TurntableRecords = append(record.TurntableRecords, &proto.TurntableDrawRecord{Index: slot.Index, ItemId: slot.ItemID, ItemNum: uint32(slot.ItemNum), DrawTime: time.Now().Unix()})
		}
		return proto.StatusCode_StatusCode_Ok
	})
	if status != proto.StatusCode_StatusCode_Ok {
		return nil, nil, nil, status
	}
	return indexes, items, changed, status
}
func turntableUsed(p *model.ActivityPeriod, pool gdconf.TurntablePool) map[uint32]uint32 {
	out := map[uint32]uint32{}
	for id, n := range p.TurntableUsed {
		out[id] = n
	}
	for _, slot := range pool.TurntablePoolItem {
		if left, ok := p.TurntableRemaining[slot.Index]; ok && slot.LimitNum > 0 && left >= 0 {
			out[slot.Index] = max(out[slot.Index], uint32(max(0, slot.LimitNum-left)))
		}
	}
	return out
}
func (g *Game) ActivityTurntableDraw(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityTurntableDrawReq)
	rsp := &proto.ActivityTurntableDrawRsp{Status: proto.StatusCode_StatusCode_ActivityClose, ActivityId: req.ActivityId}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
			// The client decrements reward_indexes when it receives DrawRsp.
			// A replay never grants again; a following authoritative notice
			// restores the persisted remaining counts after that callback.
			g.activityNotices(s)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == proto.StatusCode_StatusCode_Ok {
			// DrawRsp consumes each selected index once in the client model.
			// Sending post-draw counts first would make it subtract twice and
			// turn an exhausted one-off theme slot from 0 into -1.
			g.activityGranted(s, changed, rsp.Status)
		}
	}()
	c, r, ok := activeActivity(req.ActivityId, 6)
	if !ok {
		return
	}
	var indexes []uint32
	items, updates, status := s.WorldRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		var items, changed []*proto.ItemDetail
		var status proto.StatusCode
		indexes, items, changed, status = drawTurntable(staged, c, r, req.DrawTimes)
		return items, changed, status
	})
	if status != 1 {
		indexes = nil
	}
	rsp.Status = status
	rsp.RewardIndexes = indexes
	rsp.Rewards = items
	changed = updates
}
func (g *Game) ActivityTurntableRecord(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityTurntableRecordReq)
	rsp := &proto.ActivityTurntableRecordRsp{Status: proto.StatusCode_StatusCode_BadReq, ActivityId: req.ActivityId, Page: req.Page}
	defer g.send(s, msg.PacketId, rsp)
	c := gdconf.GetActivityCatalog()
	if c == nil || req.Page == 0 {
		return
	}
	r, ok := c.Instances[req.ActivityId]
	if !ok || r.NewActivityType != 6 {
		return
	}
	records := s.ActivityPeriod(r.ID).TurntableRecords
	rsp.TotalPage = uint32((len(records) + 9) / 10)
	rsp.Status = proto.StatusCode_StatusCode_Ok
	start := (uint64(req.Page) - 1) * 10
	if start >= uint64(len(records)) {
		return
	}
	end := min(start+10, uint64(len(records)))
	for i := start; i < end; i++ {
		rsp.Records = append(rsp.Records, records[len(records)-1-int(i)])
	}
}
