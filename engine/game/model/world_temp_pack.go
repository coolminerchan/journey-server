package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"sort"
)

// World chest gear is pending equipment, not owned inventory yet. Its stable
// preview/temporary identifiers are separate from actual inventory instances.
type WorldTempPack struct {
	Next  uint32                  `json:"next"`
	Items map[uint32]*DungeonDrop `json:"items,omitempty"`
}

func (s *Player) ReserveWorldPreview(drop *DungeonDrop) bool {
	if drop == nil || drop.PersistentWorld {
		return drop != nil
	}
	count := len(drop.Stacks) + len(drop.Gear())
	if count > 1000 || s.WorldTemp != nil && s.WorldTemp.Next > 0x0fffffff-uint32(count) {
		return false
	}
	var next uint32
	if s.WorldTemp != nil {
		next = s.WorldTemp.Next
	}
	slots := make([]uint32, count)
	for i := range slots {
		next++
		slots[i] = 0x40000000 + next
	}
	gear := []EBagItemTag{}
	for i, value := range drop.Gear() {
		copy, e := cloneGameplayGear(value, slots[len(drop.Stacks)+i])
		if e != nil {
			return false
		}
		gear = append(gear, copy)
	}
	prepared := NewDungeonDrop(drop.Index, drop.Stacks, gear)
	prepared.Slots = slots
	prepared.PersistentWorld = true
	if s.WorldTemp == nil {
		s.WorldTemp = &WorldTempPack{}
	}
	s.WorldTemp.Next = next
	*drop = *prepared
	return true
}

func (s *Player) PendingTempPack() *proto.TempPack {
	pack := s.DungeonRun.TempPack()
	if s.WorldTemp != nil {
		for _, drop := range s.WorldTemp.Items {
			if drop != nil {
				for _, item := range drop.Items(proto.PackType_PackType_TempPack) {
					pack.ItemInfos = append(pack.ItemInfos, item.MainItem)
				}
			}
		}
	}
	sort.Slice(pack.ItemInfos, func(i, j int) bool {
		a, b := pack.ItemInfos[i], pack.ItemInfos[j]
		if s.TempPackSorted {
			cfgA, cfgB := gdconf.GetItemConfigure(a.ItemId), gdconf.GetItemConfigure(b.ItemId)
			if cfgA != nil && cfgB != nil && cfgA.Quality != cfgB.Quality {
				return cfgA.Quality > cfgB.Quality
			}
			if (cfgA == nil) != (cfgB == nil) {
				return cfgA != nil
			}
			if a.ItemTag != b.ItemTag {
				return a.ItemTag < b.ItemTag
			}
			if a.ItemId != b.ItemId {
				return a.ItemId < b.ItemId
			}
		}
		return a.TempPackIndex < b.TempPackIndex
	})
	return pack
}

// Plan the temporary additions before the ordinary currency transaction commits.
// No currency, equipment, slot ledger or chest selection changes on failure.
func (s *Player) WorldTempTransaction(stacks []LifeBalance, gear []EBagItemTag, slots []uint32, commit func()) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	var equipment int
	for _, value := range gear {
		if _, ok := value.(*ItemFashionInfo); !ok {
			equipment++
		}
	}
	if len(gear) != len(slots) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if len(s.PendingTempPack().ItemInfos)+equipment > 30 {
		return nil, nil, proto.StatusCode_StatusCode_TempPackIsFull
	}
	if e := ValidateGameplayRewardGear(gear); e != nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	pending := map[uint32]*DungeonDrop{}
	var immediate []EBagItemTag
	for i, value := range gear {
		if _, ok := value.(*ItemFashionInfo); ok {
			immediate = append(immediate, value)
			continue
		}
		if slots[i] < 0x40000000 || pending[slots[i]] != nil || s.WorldTemp != nil && s.WorldTemp.Items[slots[i]] != nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		copy, e := cloneGameplayGear(value, slots[i])
		if e != nil {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		drop := NewDungeonDrop(0, nil, []EBagItemTag{copy})
		drop.Slots = []uint32{slots[i]}
		pending[slots[i]] = drop
	}
	granted, changed, status := s.GameplayTransaction(nil, stacks, immediate, func() {
		if s.WorldTemp == nil {
			s.WorldTemp = &WorldTempPack{}
		}
		if s.WorldTemp.Items == nil {
			s.WorldTemp.Items = map[uint32]*DungeonDrop{}
		}
		for slot, drop := range pending {
			s.WorldTemp.Items[slot] = drop
		}
		commit()
	})
	if status == 1 {
		for _, slot := range slots {
			if pending[slot] == nil {
				continue
			}
			items := pending[slot].Items(proto.PackType_PackType_TempPack)
			granted = append(granted, items...)
			changed = append(changed, items...)
		}
	}
	return granted, changed, status
}

func (s *Player) DiscardWorldTemp(index uint32) bool {
	if s.WorldTemp == nil || s.WorldTemp.Items[index] == nil {
		return false
	}
	delete(s.WorldTemp.Items, index)
	return true
}

func (s *Player) StoreWorldTemp() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if s.WorldTemp == nil || len(s.WorldTemp.Items) == 0 {
		return nil, nil, 1
	}
	// A live dungeon has its own settlement transaction; never partially settle
	// two different ledgers under a single store acknowledgement.
	if r := s.DungeonRun; r != nil && !r.Exited && !r.Abandoned && r.Receipt == nil {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	var slots []uint32
	for slot := range s.WorldTemp.Items {
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i] < slots[j] })
	var gear []EBagItemTag
	for _, slot := range slots {
		drop := s.WorldTemp.Items[slot]
		if drop == nil || len(drop.Stacks) != 0 || len(drop.Gear()) != 1 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		gear = append(gear, drop.Gear()...)
	}
	if e := ValidateGameplayRewardGear(gear); e != nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	return s.GameplayTransaction(nil, nil, gear, func() { s.WorldTemp.Items = nil })
}

// DepositTemporaryEquipment runs on the same shadow that changes the actor's preset.
func (s *Player) DepositTemporaryEquipment(slot uint32) (*proto.ItemInfo, proto.StatusCode) {
	var gear EBagItemTag
	var commit func()
	if slot >= 0x40000000 && s.WorldTemp != nil {
		drop := s.WorldTemp.Items[slot]
		if drop != nil && len(drop.Stacks) == 0 && len(drop.Gear()) == 1 {
			gear = drop.Gear()[0]
			commit = func() { delete(s.WorldTemp.Items, slot) }
		}
	} else if run := s.DungeonRun; slot != 0 && run != nil && !run.Abandoned && !run.Exited && run.Receipt == nil {
		for _, drop := range run.Drops {
			if drop == nil {
				continue
			}
			for i, index := range drop.Slots {
				n := i - len(drop.Stacks)
				if index != slot || n < 0 || n >= len(drop.Gear()) || (!drop.Picked && !drop.Selected[i]) || drop.Discarded[i] || drop.Granted[i] {
					continue
				}
				gear = drop.Gear()[n]
				commit = func() {
					if drop.Granted == nil {
						drop.Granted = map[int]bool{}
					}
					drop.Granted[i] = true
				}
			}
		}
	}
	switch gear.(type) {
	case *ItemWeaponInfo, *ItemArmorInfo:
	default:
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	items, _, code := s.GameplayTransaction(nil, nil, []EBagItemTag{gear}, commit)
	if code != 1 {
		return nil, code
	}
	if len(items) != 1 || items[0].GetMainItem() == nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	return items[0].GetMainItem(), 1
}
