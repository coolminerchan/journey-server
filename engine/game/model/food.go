package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"sort"
	"time"
)

type FoodBuff struct {
	ID   uint32 `json:"id"`
	Ends int64  `json:"ends"`
}

func (s *Player) UseFood(id, num uint32, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	c := gdconf.GetLifeUtilityConfig()
	if c == nil || num != 1 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	r := c.Foods[id]
	if r == nil || r.BuffID == 0 || r.NewCookFoodEffectType != 1 || r.FoodEffectTypeParam < 1 || r.FoodEffectTypeParam > 86400 {
		return nil, nil, proto.StatusCode_StatusCode_ModuleClose
	}
	bonus := s.LifeSkillEffect(1, 2)
	if math.IsNaN(bonus) || math.IsInf(bonus, 0) || bonus < 0 || bonus > 10 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	seconds := int64(math.Round(float64(r.FoodEffectTypeParam) * (1 + bonus)))
	if now.Unix() > math.MaxInt64-seconds {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	// The same effect category is refreshed, never stacked by repeated meals.
	return s.LifeTransaction(map[uint32]int64{id: 1}, nil, func() {
		if s.FoodBuffs == nil {
			s.FoodBuffs = map[int32]*FoodBuff{}
		}
		s.FoodBuffs[r.NewCookFoodAffectType] = &FoodBuff{ID: r.BuffID, Ends: now.Unix() + seconds}
	})
}
func (s *Player) PlayerFoodBuffs(now time.Time) []*proto.PlayerBuff {
	ids := []int{}
	for kind, b := range s.FoodBuffs {
		if b != nil && b.Ends > now.Unix() {
			ids = append(ids, int(kind))
		}
	}
	sort.Ints(ids)
	buffs := []*proto.Buff{}
	for _, id := range ids {
		b := s.FoodBuffs[int32(id)]
		buffs = append(buffs, &proto.Buff{BuffId: b.ID, EndTime: b.Ends})
	}
	result := []*proto.PlayerBuff{{SystemType: proto.BuffSystemType_BuffSystemType_Life, BuffLst: buffs}}
	global := &proto.PlayerBuff{SystemType: proto.BuffSystemType_BuffSystemType_Global}
	for _, id := range []uint32{481, 491} {
		if end := s.FashionBuffs[id]; end > now.Unix() {
			global.BuffLst = append(global.BuffLst, &proto.Buff{BuffId: id, EndTime: end})
		}
	}
	// Include the empty global group after the last effect expires to clear the client cache.
	if s.FashionBuffs != nil {
		result = append(result, global)
	}
	return result
}
func (s *Player) ExpireFoodBuffs(now time.Time) bool {
	changed := false
	for id, end := range s.FashionBuffs {
		if end <= now.Unix() {
			delete(s.FashionBuffs, id)
			changed = true
		}
	}
	for kind, b := range s.FoodBuffs {
		if b == nil || b.Ends <= now.Unix() {
			delete(s.FoodBuffs, kind)
			changed = true
		}
	}
	if changed {
		s.SetActiveTime()
	}
	return changed
}

// Fashion potions share their family's global effect and extend its remaining duration.
func (s *Player) UseFashionPotion(id, num uint32, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	days := [...]int64{1, 3, 7, 30, 15}
	base := uint32(481)
	if id >= 491 {
		base = 491
	}
	if id < base || id-base >= uint32(len(days)) || num == 0 || num > 1000 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	seconds := days[id-base] * 86400 * int64(num)
	end := max(now.Unix(), s.FashionBuffs[base])
	if end > math.MaxInt64-seconds {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.LifeTransaction(map[uint32]int64{id: int64(num)}, nil, func() {
		if s.FashionBuffs == nil {
			s.FashionBuffs = map[uint32]int64{}
		}
		s.FashionBuffs[base] = end + seconds
	})
}
