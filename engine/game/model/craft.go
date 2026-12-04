package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/proto"
	"math"
	"sort"
	"time"
)

type CraftModel struct {
	Counts map[uint32]map[uint32]uint64 `json:"counts,omitempty"`
}
type CraftReceipt struct {
	Kind     proto.LifeType
	RecipeID uint32
	Response *proto.HandicraftRsp
}
type CraftSession struct {
	Login        string
	Receipts     map[uint32]CraftReceipt
	Order        []uint32
	EvictedBelow uint32
}
type HandicraftRecipe struct {
	Kind                             proto.LifeType
	Fashion                          *ItemFashionInfo
	ID, MinLevel, EnergyID, OutputID uint32
	Energy                           int64
	Materials                        map[uint32]int64
	OutputTag                        proto.EBagItemTag
	SuccessRate                      float64
	Process                          bool
	Duration                         time.Duration
}
type HandicraftEffects struct {
	SuccessAdd, ProcessAdd, MaterialReduction, ReturnChance, ExtraChance float64
	RestoreEnergy, ReturnCount                                           int64
}

func (s *Player) CraftCounts(kind proto.LifeType) []*proto.LifeAchieveCount {
	out := []*proto.LifeAchieveCount{}
	if s.Craft == nil {
		return out
	}
	keys := []uint32{}
	for id := range s.Craft.Counts[uint32(kind)] {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, id := range keys {
		out = append(out, &proto.LifeAchieveCount{Id: id, Count: s.Craft.Counts[uint32(kind)][id]})
	}
	return out
}

// One game-loop operation: validate every debit and final balance under the
// inventory lock, then publish all balances together. Failed validation is inert.
func (s *Player) Handicraft(packet uint32, recipe *HandicraftRecipe, effects HandicraftEffects, now time.Time, random func() float64) (*proto.HandicraftRsp, *proto.PackNotice) {
	rsp := &proto.HandicraftRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	if recipe == nil || random == nil {
		return rsp, nil
	}
	kind := recipe.Kind
	if kind == 0 {
		kind = proto.LifeType_LifeType_Handicraft
	}
	if kind != 1 && kind != 3 && kind != 4 && kind != 5 {
		return rsp, nil
	}
	if packet == 0 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return rsp, nil
	}
	if s.CraftSession == nil || s.CraftSession.Login != s.LoginUUID {
		s.CraftSession = &CraftSession{Login: s.LoginUUID, Receipts: map[uint32]CraftReceipt{}}
	}
	session := s.CraftSession
	if previous, ok := session.Receipts[packet]; ok {
		if previous.RecipeID != recipe.ID || previous.Kind != kind {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			return rsp, nil
		}
		return pb.Clone(previous.Response).(*proto.HandicraftRsp), nil
	}
	if packet <= session.EvictedBelow {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return rsp, nil
	}
	// The client submits one RPC per result in a batch and already plays its
	// production timer. Packet receipts, not recipe animation time, deduplicate it.
	life := s.GetLifeInfo(kind)
	if life.GetLifeBaseInfo().GetLevel() < recipe.MinLevel {
		rsp.Status = proto.StatusCode_StatusCode_LifeLvNotEnough
		return rsp, nil
	}
	if recipe.ID == 0 || recipe.OutputID == 0 || recipe.Energy < 0 || recipe.Duration < 0 || recipe.Duration > time.Hour || math.IsNaN(recipe.SuccessRate) || math.IsInf(recipe.SuccessRate, 0) || recipe.SuccessRate < 0 || recipe.SuccessRate > 1 {
		return rsp, nil
	}
	for _, v := range []float64{effects.SuccessAdd, effects.ProcessAdd, effects.MaterialReduction, effects.ReturnChance, effects.ExtraChance} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return rsp, nil
		}
	}
	if effects.RestoreEnergy < 0 || effects.RestoreEnergy > recipe.Energy || effects.ReturnCount < 0 || effects.ReturnCount > 1000 {
		return rsp, nil
	}
	switch recipe.OutputTag {
	case proto.EBagItemTag_EBagItemTag_Material, proto.EBagItemTag_EBagItemTag_DyeStuff, proto.EBagItemTag_EBagItemTag_Item, proto.EBagItemTag_EBagItemTag_Catcher, proto.EBagItemTag_EBagItemTag_StrengthStone, proto.EBagItemTag_EBagItemTag_Gift, proto.EBagItemTag_EBagItemTag_Food, proto.EBagItemTag_EBagItemTag_Furniture, proto.EBagItemTag_EBagItemTag_Currency, proto.EBagItemTag_EBagItemTag_IntimacyGift, proto.EBagItemTag_EBagItemTag_Fashion:
	default:
		rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		return rsp, nil
	}
	costs := map[uint32]int64{}
	materialIDs := []uint32{}
	for id, num := range recipe.Materials {
		if id == 0 || num <= 0 || num > math.MaxInt32 {
			return rsp, nil
		}
		// Fractional discounted ingredients round up, with at least one unit.
		cost := int64(math.Ceil(float64(num)*(1-effects.MaterialReduction) - 1e-6))
		if cost < 1 {
			cost = 1
		}
		costs[id] += cost
		materialIDs = append(materialIDs, id)
	}
	sort.Slice(materialIDs, func(i, j int) bool { return materialIDs[i] < materialIDs[j] })
	if recipe.Energy > 0 {
		if recipe.EnergyID == 0 {
			return rsp, nil
		}
		costs[recipe.EnergyID] += recipe.Energy
	}
	i := s.GetItemModel()
	i.transactionLock.Lock()
	defer i.transactionLock.Unlock()
	items := i.GetItemBaseMap()
	fashion := recipe.OutputTag == proto.EBagItemTag_EBagItemTag_Fashion
	if fashion {
		if recipe.Fashion == nil || recipe.Fashion.ItemBaseInfo == nil || recipe.Fashion.ItemId != recipe.OutputID || recipe.Fashion.OutfitId == 0 || effects.ExtraChance != 0 {
			return rsp, nil
		}
	}
	if current := items[recipe.OutputID]; current != nil && (current.Num < 0 || current.ItemType != recipe.OutputTag) {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return rsp, nil
	}
	for id, num := range costs {
		if items[id] == nil || items[id].Num < num {
			rsp.Status = proto.StatusCode_StatusCode_ItemNotEnough
			return rsp, nil
		}
	}
	if s.Craft != nil && s.Craft.Counts[uint32(kind)][recipe.ID] == math.MaxUint64 {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return rsp, nil
	}
	rate := recipe.SuccessRate + effects.SuccessAdd
	if recipe.Process {
		rate = recipe.SuccessRate + effects.ProcessAdd
	}
	if rate > 1 {
		rate = 1
	}
	success := random() < rate
	quantity := int64(1)
	if success && effects.ExtraChance > 0 && random() < effects.ExtraChance {
		quantity++
	}
	if success && s.Craft != nil && s.Craft.Counts[uint32(kind)][recipe.ID] > math.MaxUint64-uint64(quantity) {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return rsp, nil
	}
	deltas := map[uint32]int64{}
	for id, num := range costs {
		deltas[id] = -num
	}
	returns := []*proto.BaseItem{}
	if success {
		if !fashion {
			deltas[recipe.OutputID] += quantity
		}
		if recipe.EnergyID != 0 {
			deltas[recipe.EnergyID] += effects.RestoreEnergy
		}
		if len(materialIDs) > 0 && effects.ReturnCount > 0 && random() < effects.ReturnChance {
			index := int(random() * float64(len(materialIDs)))
			if index >= len(materialIDs) {
				index = len(materialIDs) - 1
			}
			id := materialIDs[index]
			n := effects.ReturnCount
			if n > costs[id] {
				n = costs[id]
			}
			deltas[id] += n
			returns = append(returns, &proto.BaseItem{ItemId: id, Num: n})
		}
	}
	for id, delta := range deltas {
		old := int64(0)
		if items[id] != nil {
			old = items[id].Num
		}
		if delta > 0 && old > math.MaxInt64-delta || delta < 0 && old < -delta {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return rsp, nil
		}
	}
	changed := []uint32{}
	for id := range deltas {
		changed = append(changed, id)
	}
	sort.Slice(changed, func(a, b int) bool { return changed[a] < changed[b] })
	notice := &proto.PackNotice{Status: proto.StatusCode_StatusCode_Ok, Items: []*proto.ItemDetail{}}
	for _, id := range changed {
		if items[id] == nil {
			items[id] = &ItemBaseInfo{ItemId: id, ItemType: recipe.OutputTag, PackType: proto.PackType_PackType_Inventory}
		}
		items[id].Num += deltas[id]
		notice.Items = append(notice.Items, items[id].ItemDetail())
	}
	// Production computes its own net balances, including skill refunds.
	// Only energy actually spent on this new result advances spend objectives.
	if energyDelta := deltas[11]; energyDelta < 0 {
		s.RecordActivityCosts(map[uint32]int64{11: -energyDelta})
	}
	result := &proto.LifeCommonResult{IsSuccess: success, LifeType: kind, ResultItems: []*proto.ItemDetail{}, SkillReturnItems: returns, IsLuckyReturn: len(returns) > 0}
	if success {
		if fashion {
			value := i.GetItemFashionMap()[recipe.Fashion.OutfitId]
			if value == nil {
				created := *recipe.Fashion
				base := *recipe.Fashion.ItemBaseInfo
				created.ItemBaseInfo = &base
				value = &created
				i.GetItemFashionMap()[value.OutfitId] = value
			}
			// Repeated sewing advances the recipe without duplicating the outfit
			// or resetting the existing dye schemes.
			result.ResultItems = append(result.ResultItems, value.ItemDetail())
			notice.Items = append(notice.Items, value.ItemDetail())
		} else {
			output := &ItemBaseInfo{ItemId: recipe.OutputID, Num: quantity, ItemType: recipe.OutputTag, PackType: proto.PackType_PackType_Inventory}
			result.ResultItems = append(result.ResultItems, output.ItemDetail())
		}
		if s.Craft == nil {
			s.Craft = &CraftModel{}
		}
		if s.Craft.Counts == nil {
			s.Craft.Counts = map[uint32]map[uint32]uint64{}
		}
		key := uint32(kind)
		if s.Craft.Counts[key] == nil {
			s.Craft.Counts[key] = map[uint32]uint64{}
		}
		s.Craft.Counts[key][recipe.ID] += uint64(quantity)
	}
	rsp.Status = proto.StatusCode_StatusCode_Ok
	rsp.LifeCommonResult = result
	session.Receipts[packet] = CraftReceipt{Kind: kind, RecipeID: recipe.ID, Response: pb.Clone(rsp).(*proto.HandicraftRsp)}
	session.Order = append(session.Order, packet)
	if len(session.Order) > 64 {
		if session.Order[0] > session.EvictedBelow {
			session.EvictedBelow = session.Order[0]
		}
		delete(session.Receipts, session.Order[0])
		session.Order = session.Order[1:]
	}
	return rsp, notice
}
