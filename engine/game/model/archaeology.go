package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"maps"
	"math/rand/v2"
	"slices"
)

type ArchaeologyState struct {
	Discovered    map[uint32]bool                            `json:"discovered,omitempty"`
	Illustrations map[proto.EArchaeologyType]map[uint32]bool `json:"illustrations,omitempty"`
	Milestones    map[uint32]bool                            `json:"milestones,omitempty"`
	Counts        map[uint32]uint64                          `json:"counts,omitempty"`
}

func (s *Player) ArchaeologyState() *ArchaeologyState {
	if s.Archaeology == nil {
		s.Archaeology = &ArchaeologyState{}
	}
	a := s.Archaeology
	if a.Discovered == nil {
		a.Discovered = map[uint32]bool{}
	}
	if a.Illustrations == nil {
		a.Illustrations = map[proto.EArchaeologyType]map[uint32]bool{}
	}
	if a.Milestones == nil {
		a.Milestones = map[uint32]bool{}
	}
	if a.Counts == nil {
		a.Counts = map[uint32]uint64{}
	}
	return a
}
func (s *Player) RecordExhibit(id uint32) {
	if c := gdconf.GetArchaeology(); c != nil && c.ItemIDs[id] {
		s.ArchaeologyState().Discovered[id] = true
	}
}
func (s *Player) ExhibitDiscovered(id uint32) bool {
	if s.Archaeology != nil && s.Archaeology.Discovered[id] {
		return true
	}
	if s.Item != nil {
		for _, m := range s.Item.TreasureMaps {
			if m != nil && m.ItemId == id {
				return true
			}
		}
	}
	return s.OwnsShopItem(id)
}
func (s *Player) RestoreExhibitReceipts(r *proto.TreasureIllustrationInfoRsp) {
	if r == nil || r.Status != 1 {
		return
	}
	a := s.ArchaeologyState()
	for typ, ids := range map[proto.EArchaeologyType][]uint32{0: r.BookReward, 1: r.TreasureReward, 2: r.UtensilReward, 4: r.ShovelReward} {
		if a.Illustrations[typ] == nil {
			a.Illustrations[typ] = map[uint32]bool{}
		}
		for _, id := range ids {
			if id != 0 {
				a.Illustrations[typ][id] = true
			}
		}
	}
	for _, v := range r.Achieves {
		if v != nil {
			for _, g := range v.TreasureAchieve_ {
				if g != nil {
					a.Counts[g.AchieveId] = max(a.Counts[g.AchieveId], g.Count)
				}
			}
			for _, id := range v.RewardedTreasureAchieveIdLst {
				a.Milestones[id] = true
			}
		}
	}
}

func (s *Player) NeedsTreasureMaps() bool {
	c := gdconf.GetArchaeology()
	if s.Item == nil || c == nil {
		return false
	}
	for _, m := range s.Item.TreasureMaps {
		if m == nil {
			continue
		}
		conf := gdconf.GetSceneInfo(m.SceneId)
		if conf == nil {
			return true
		}
		if _, ok := conf.DigSitesByPoint[[2]uint32{m.GatherPointIndex, m.LifeGatherPointIndex}]; !ok {
			return true
		}
	}
	if len(s.Item.TreasureMaps) >= 64 {
		return false
	}
	for _, r := range c.Exhibits[proto.EArchaeologyType_EArchaeologyType_TreasureMap] {
		if stack := s.Item.ItemBaseInfo[r.ItemID]; stack != nil && stack.Num > 0 {
			return true
		}
	}
	return false
}
func treasureDetail(m *proto.TreasureInstance) *proto.ItemDetail {
	return &proto.ItemDetail{PackType: proto.PackType_PackType_Inventory, MainItem: &proto.ItemInfo{ItemId: m.ItemId, ItemTag: proto.EBagItemTag_EBagItemTag_TreasureMap, Item: &proto.ItemInfo_Treasure{Treasure: m}}}
}

// Older engines stored maps as stacks. Materialize a bounded prefix so a large
// existing stack can be opened progressively without allocating a copy per unit.
func (s *Player) PrepareTreasureMaps() ([]*proto.ItemDetail, proto.StatusCode) {
	bag := s.GetItemModel()
	available := 0
	for _, m := range bag.TreasureMaps {
		if m == nil {
			continue
		}
		conf := gdconf.GetSceneInfo(m.SceneId)
		if conf == nil || len(conf.DigSites) == 0 {
			conf = gdconf.GetSceneInfo(1)
			m.SceneId = 1
		}
		if conf == nil || len(conf.DigSites) == 0 {
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		spot, ok := conf.DigSitesByPoint[[2]uint32{m.GatherPointIndex, m.LifeGatherPointIndex}]
		if !ok || spot.Group != m.GatherPointIndex {
			spot = conf.DigSites[rand.IntN(len(conf.DigSites))]
			m.GatherPointIndex = spot.Group
			m.LifeGatherPointIndex = spot.Point
		}
		available++
	}
	var added []*proto.ItemDetail
	c := gdconf.GetArchaeology()
	if c == nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	for _, r := range c.Exhibits[proto.EArchaeologyType_EArchaeologyType_TreasureMap] {
		stack := bag.GetItemBaseInfo(r.ItemID)
		if stack == nil || stack.Num <= 0 {
			continue
		}
		s.RecordExhibit(r.ItemID)
		conf := gdconf.GetSceneInfo(1)
		if conf == nil || len(conf.DigSites) == 0 {
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if bag.TreasureMaps == nil {
			bag.TreasureMaps = map[uint32]*proto.TreasureInstance{}
		}
		for stack.Num > 0 && available < 64 {
			id, ok := bag.nextFreeGearIndex(bag.InstanceIndex)
			if !ok {
				return nil, proto.StatusCode_StatusCode_SysErr
			}
			spot := conf.DigSites[rand.IntN(len(conf.DigSites))]
			m := &proto.TreasureInstance{InstanceId: id, ItemId: r.ItemID, SceneId: 1, GatherPointIndex: spot.Group, LifeGatherPointIndex: spot.Point}
			bag.InstanceIndex = id
			bag.TreasureMaps[id] = m
			stack.Num--
			available++
			added = append(added, treasureDetail(m))
		}
	}
	return added, 1
}
func (s *Player) TreasureInventory() []*proto.ItemDetail {
	var items []*proto.ItemDetail
	bag := s.GetItemModel()
	for _, id := range slices.Sorted(maps.Keys(bag.TreasureMaps)) {
		if m := bag.TreasureMaps[id]; m != nil {
			items = append(items, treasureDetail(m))
		}
	}
	return items
}
