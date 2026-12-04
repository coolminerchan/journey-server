package model

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
	"strconv"
)

func giftStack(tag proto.EBagItemTag) bool {
	return gameplayStackTag(tag) && tag != proto.EBagItemTag_EBagItemTag_Expression
}

func (s *Player) giftCandidates(def *gdconf.GiftBagDefinition) ([]gdconf.GiftCandidate, error) {
	if def == nil || def.Config == nil || def.Problem != "" {
		return nil, fmt.Errorf("gift definition unavailable")
	}
	level := s.shopLevel()
	if level < uint32(def.Config.PlayerLv) {
		return nil, fmt.Errorf("gift player level is too low")
	}
	var eligible []gdconf.GiftCandidate
	groups, matched := map[int]bool{}, map[int]bool{}
	for _, candidate := range def.Candidates {
		r := candidate.Row
		if r == nil || r.ItemID <= 0 || gdconf.GetItemConfigure(uint32(r.ItemID)) == nil || r.ItemMinCount < 1 || r.ItemMaxCount < r.ItemMinCount || r.ItemMaxCount > 1000000 || r.MinLevelLimit < 0 || r.MaxLevelLimit < r.MinLevelLimit {
			return nil, fmt.Errorf("invalid gift reward")
		}
		groups[candidate.Group] = true
		if r.MaxLevelLimit > 0 && (int64(level) < int64(r.MinLevelLimit) || int64(level) > int64(r.MaxLevelLimit)) {
			continue
		}
		owned := true
		for _, required := range r.NeedItems {
			if required <= 0 || !s.OwnsShopItem(uint32(required)) {
				owned = false
				break
			}
		}
		if !owned {
			continue
		}
		matched[candidate.Group] = true
		eligible = append(eligible, candidate)
	}
	if len(eligible) == 0 {
		return nil, fmt.Errorf("no eligible gift outcome")
	}
	if def.Rule.Mode == "fixed" && len(groups) != len(matched) {
		return nil, fmt.Errorf("a fixed gift component is unavailable")
	}
	if def.Rule.Probability == "configured_equal_20" && len(eligible) != 5 {
		return nil, fmt.Errorf("explicit twenty-percent distribution cannot be preserved")
	}
	return eligible, nil
}

func (s *Player) giftGrant(giftID uint32, costs map[uint32]int64, rewards []gdconf.ActivityReward) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if len(rewards) == 0 || len(rewards) > 10000 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	var other []gdconf.ActivityReward
	var balances []LifeBalance
	var gearRewards []gdconf.GameplayReward
	var lifeGear []EBagItemTag
	for _, reward := range rewards {
		item := gdconf.GetItemConfigure(reward.ItemID)
		if item == nil || reward.ItemNum < 1 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if item.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Weapon) && gdconf.FixedGiftLifeWeaponAllowed(giftID, reward.ItemID) {
			if reward.ItemNum > 500 {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			for n := int64(0); n < reward.ItemNum; n++ {
				value := GenItemWeaponInfoAtCap(reward.ItemID, min(uint32(100), max(uint32(1), s.shopLevel())))
				if value == nil {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				lifeGear = append(lifeGear, value)
			}
		} else if item.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Weapon) || item.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Armor) {
			gearRewards = append(gearRewards, gdconf.GameplayReward{ItemID: reward.ItemID, Min: reward.ItemNum, Max: reward.ItemNum})
		} else if giftStack(proto.EBagItemTag(item.NewBagItemTag)) {
			remaining := reward.ItemNum
			for remaining > 0 {
				amount := min(remaining, int64(math.MaxInt32))
				balances = append(balances, LifeBalance{ID: reward.ItemID, Count: amount, Tag: proto.EBagItemTag(item.NewBagItemTag)})
				remaining -= amount
				if len(balances) > 10000 {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
			}
		} else {
			other = append(other, reward)
		}
	}
	var gear []EBagItemTag
	if len(gearRewards) > 0 {
		var err error
		_, gear, err = PrepareGameplayItemsWithEquipmentCap(gearRewards, func(n int64) int64 { return rand.Int64N(n) }, min(uint32(100), max(uint32(1), s.shopLevel())))
		if err != nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
	}
	initialIndex := s.GetItemModel().InstanceIndex
	granted, changed, status := s.ActivityTransaction(costs, nil, func(*Player) proto.StatusCode { return 1 })
	if status != 1 {
		return nil, nil, status
	}
	for len(other) > 0 {
		count := min(len(other), 1000)
		items, updates, st := s.ActivityTransaction(nil, other[:count], func(*Player) proto.StatusCode { return 1 })
		if st != 1 {
			return nil, nil, st
		}
		granted = append(granted, items...)
		changed = append(changed, updates...)
		other = other[count:]
	}
	for len(gear) > 0 || len(balances) > 0 {
		count := min(len(gear), 1000)
		items, updates, st := s.GameplayTransaction(nil, balances, gear[:count], func() {})
		if st != 1 {
			return nil, nil, st
		}
		granted = append(granted, items...)
		changed = append(changed, updates...)
		gear = gear[count:]
		balances = nil
	}
	if len(lifeGear) > 0 {
		// Only called on the detached capability/transaction player. Qualify the
		// narrow Life binding above, then reuse the normal typed slot allocator.
		prepared, index, err := s.GetItemModel().stageGameplayGear(lifeGear)
		if err != nil {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		items := s.GetItemModel().commitGameplayGear(prepared, index)
		granted = append(granted, items...)
		changed = append(changed, items...)
	}
	if s.GetItemModel().InstanceIndex < initialIndex {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	return granted, changed, 1
}

// Capability checks all legal possible outcomes on detached player copies.
// Invalid candidates reject the bag instead of silently changing its odds.
func (s *Player) CheckGiftBag(itemID uint32) error {
	return s.checkGiftBag(itemID, map[uint32]bool{}, 0)
}

func (s *Player) checkGiftBag(itemID uint32, seen map[uint32]bool, depth int) error {
	if depth >= 8 || seen[itemID] {
		return fmt.Errorf("gift dependency cycle or depth limit")
	}
	item := gdconf.GetItemConfigure(itemID)
	if item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Gift) || item.RelateID <= 0 {
		return fmt.Errorf("invalid gift item")
	}
	def := gdconf.GetGiftBag(uint32(item.RelateID))
	candidates, err := s.giftCandidates(def)
	if err != nil {
		return err
	}
	seen[itemID] = true
	defer delete(seen, itemID)
	var fixed []gdconf.ActivityReward
	for _, candidate := range candidates {
		row := candidate.Row
		if child := gdconf.GetItemConfigure(uint32(row.ItemID)); child != nil && child.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Gift) {
			if err = s.checkGiftBag(uint32(row.ItemID), seen, depth+1); err != nil {
				return err
			}
		}
		maximum := gdconf.ActivityReward{ItemID: uint32(row.ItemID), ItemNum: int64(row.ItemMaxCount)}
		if def.Rule.Mode == "fixed" {
			fixed = append(fixed, maximum)
			continue
		}
		if err = s.probeGiftRewards(itemID, []gdconf.ActivityReward{maximum}); err != nil {
			return err
		}
	}
	if len(fixed) > 0 {
		return s.probeGiftRewards(itemID, fixed)
	}
	return nil
}

func (s *Player) probeGiftRewards(giftID uint32, rewards []gdconf.ActivityReward) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	probe := &Player{UserId: s.UserId}
	if err = json.Unmarshal(raw, probe); err != nil {
		return err
	}
	if _, _, status := probe.giftGrant(giftID, nil, rewards); status != 1 {
		return fmt.Errorf("gift reward cannot be prepared (%d)", status)
	}
	return nil
}

// giftOpening prepares a single explicit opening, without changing inventory
// or committing a database write. Shop purchases use it in their own complete
// cost / contents / purchase-limit transaction; existing bags still use ItemUse.
func (s *Player) giftOpening(itemID, num, chosen uint32) (uint32, []gdconf.ActivityReward, proto.StatusCode) {
	limit := gdconf.GetGlobalConfigConfigure("Gift_Max_Count")
	if limit == nil || len(limit.Values) != 1 {
		return 0, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	maximum, err := strconv.ParseUint(limit.Values[0], 10, 32)
	if err != nil || maximum == 0 || maximum > 1000 || num == 0 || uint64(num) > maximum {
		return 0, nil, proto.StatusCode_StatusCode_BadReq
	}
	item := gdconf.GetItemConfigure(itemID)
	if item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Gift) || item.RelateID <= 0 {
		return 0, nil, proto.StatusCode_StatusCode_BadReq
	}
	def := gdconf.GetGiftBag(uint32(item.RelateID))
	if def == nil || def.Rule.Mode == "choice" && (chosen == 0 || num != 1) || def.Rule.Mode != "choice" && chosen != 0 {
		return 0, nil, proto.StatusCode_StatusCode_BadReq
	}
	if s.CheckGiftBag(itemID) != nil {
		return 0, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	candidates, err := s.giftCandidates(def)
	if err != nil {
		return 0, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if def.Rule.Mode == "choice" {
		var selected []gdconf.GiftCandidate
		for _, candidate := range candidates {
			if uint32(candidate.Row.ItemID) == chosen {
				selected = append(selected, candidate)
			}
		}
		if len(selected) != 1 {
			return 0, nil, proto.StatusCode_StatusCode_BadReq
		}
		candidates = selected
	}
	var rewards []gdconf.ActivityReward
	stackIndex := map[uint32]int{}
	for n := uint32(0); n < num; n++ {
		selected := candidates
		if def.Rule.Mode == "random_one" {
			selected = []gdconf.GiftCandidate{candidates[rand.IntN(len(candidates))]}
		}
		for _, candidate := range selected {
			row := candidate.Row
			quantity := int64(row.ItemMinCount)
			if row.ItemMaxCount > row.ItemMinCount {
				quantity += rand.Int64N(int64(row.ItemMaxCount-row.ItemMinCount) + 1)
			}
			id := uint32(row.ItemID)
			if giftStack(proto.EBagItemTag(gdconf.GetItemConfigure(id).NewBagItemTag)) {
				if index, exists := stackIndex[id]; exists {
					if rewards[index].ItemNum > math.MaxInt64-quantity {
						return 0, nil, proto.StatusCode_StatusCode_BadReq
					}
					rewards[index].ItemNum += quantity
				} else {
					stackIndex[id] = len(rewards)
					rewards = append(rewards, gdconf.ActivityReward{ItemID: id, ItemNum: quantity})
				}
			} else {
				rewards = append(rewards, gdconf.ActivityReward{ItemID: id, ItemNum: quantity})
			}
			if len(rewards) > 10000 {
				return 0, nil, proto.StatusCode_StatusCode_BadReq
			}
		}
	}
	return uint32(item.RelateID), rewards, proto.StatusCode_StatusCode_Ok
}

func (s *Player) UseGiftBag(itemID, num, chosen uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	giftID, rewards, status := s.giftOpening(itemID, num, chosen)
	if status != proto.StatusCode_StatusCode_Ok {
		return nil, nil, status
	}
	return s.QuestRewardSnapshot(func(staged *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return staged.giftGrant(giftID, map[uint32]int64{itemID: int64(num)}, rewards)
	})
}

type purchasedGiftOpening struct {
	giftID  uint32
	rewards []gdconf.ActivityReward
}

// Purchasing a non-choice gift now opens its wrappers immediately. The manual
// ItemUse contract above still grants child bags as configured. Each leaf keeps
// its own gift context, so a nested fixed Life reward cannot escape its tuple.
func (s *Player) purchasedGiftOpenings(itemID, num uint32) ([]purchasedGiftOpening, proto.StatusCode) {
	var openings []purchasedGiftOpening
	var rows int
	var visit func(uint32, uint32, map[uint32]bool, int) proto.StatusCode
	visit = func(id, quantity uint32, ancestors map[uint32]bool, depth int) proto.StatusCode {
		if depth > 8 || ancestors[id] || len(openings) >= 1000 {
			return proto.StatusCode_StatusCode_CfgNotFound
		}
		item := gdconf.GetItemConfigure(id)
		if item == nil || item.RelateID <= 0 {
			return proto.StatusCode_StatusCode_CfgNotFound
		}
		definition := gdconf.GetGiftBag(uint32(item.RelateID))
		if definition == nil || definition.Rule.Mode == "choice" {
			return proto.StatusCode_StatusCode_ModuleClose
		}
		giftID, rewards, status := s.giftOpening(id, quantity, 0)
		if status != 1 {
			return status
		}
		ancestors[id] = true
		defer delete(ancestors, id)
		var leaves []gdconf.ActivityReward
		for _, reward := range rewards {
			child := gdconf.GetItemConfigure(reward.ItemID)
			if child == nil {
				return proto.StatusCode_StatusCode_CfgNotFound
			}
			if child.NewBagItemTag == int32(proto.EBagItemTag_EBagItemTag_Gift) {
				if reward.ItemNum <= 0 || reward.ItemNum > math.MaxUint32 {
					return proto.StatusCode_StatusCode_BadReq
				}
				if status = visit(reward.ItemID, uint32(reward.ItemNum), ancestors, depth+1); status != 1 {
					return status
				}
			} else {
				leaves = append(leaves, reward)
				rows++
				if rows > 10000 {
					return proto.StatusCode_StatusCode_BadReq
				}
			}
		}
		if len(leaves) > 0 {
			openings = append(openings, purchasedGiftOpening{giftID: giftID, rewards: leaves})
		}
		return proto.StatusCode_StatusCode_Ok
	}
	status := visit(itemID, num, map[uint32]bool{}, 0)
	if status != 1 {
		return nil, status
	}
	return openings, status
}
