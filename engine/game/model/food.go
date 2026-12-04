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
	return []*proto.PlayerBuff{{SystemType: proto.BuffSystemType_BuffSystemType_Life, BuffLst: buffs}}
}
func (s *Player) ExpireFoodBuffs(now time.Time) bool {
	changed := false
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
