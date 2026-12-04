package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"time"
)

func worldLoot(s *model.Player, tag int32) ([]model.LifeBalance, []model.EBagItemTag, error) {
	if tag > 1 {
		level, err := equipmentRewardPlayerLevel(s)
		if err != nil {
			return nil, nil, err
		}
		return localDungeonLoot(tag, s.GetSceneModel().GetWorldLevel(), level)
	}
	// The preserved client lacks server-only ordinary-monster loot tables.
	// Supply bounded local currency, never arbitrary inventory materials.
	specs := []gdconf.GameplayReward{{ItemID: 101, Min: 5, Max: 15}}
	// Material is an inventory category, not a combat drop pool: it includes
	// archaeological book chapters and event/quest items. Do not sample it.
	// The retained gold quantity is an explicit local fallback, not an
	// assertion of an official drop rate. Explicit monster pools take priority.
	return model.PrepareGameplayItems(specs, rand.Int64N)
}

func (g *Game) worldMonsterDead(s *model.Player, sp *ScenePlayer, index, id uint32, tag int32, packet ...uint64) (*proto.DropItem, proto.StatusCode) {
	bag := sp.CurScene.GetTempPack()
	var event string
	prior, ok := bag.MonsterDrops[index]
	priorID := bag.MonsterIDs[index]
	if index == 0 {
		event = zeroMonsterEvent(packet, &bag.ZeroMonsterNonce, s.LoginUUID, &bag.ZeroMonsterSession, &bag.ZeroMonsterEpoch)
		prior, ok = bag.MonsterZeroDrops[event]
		priorID = bag.MonsterZeroIDs[event]
	}
	if ok {
		if priorID != id {
			return nil, proto.StatusCode_StatusCode_BadReq
		}
		drop := bag.WorldDrops[prior]
		if drop == nil {
			return nil, 1
		}
		return monsterGroundDrop(drop), 1
	}
	if len(bag.MonsterDrops)+len(bag.MonsterZeroDrops) >= 10000 {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	stacks, gear, err := g.monsterRewards(s, id, tag, false)
	if err != nil {
		reportRewardFailure("world monster", err)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	coins, ground := splitMonsterCoins(stacks)
	drop := bag.StageWorldDrop(ground, gear)
	if drop == nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	// Reserve the ground drop before settling coins; no response exposes this
	// reservation until the synchronous wallet snapshot has committed.
	questChanged := map[uint32]bool{}
	_, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		items, delta, code := p.GameplayTransaction(nil, coins, nil, func() {
			p.RecordActivityEvent(1, id, 1)
			p.RecordActivityEvent(86, 0, 1)
			p.RecordActivityEvent(106, sp.CurScene.GetSceneId(), 1)
		})
		if code != 1 {
			return nil, nil, code
		}
		a, b, code := delegateGains(p, 1, map[uint32]uint32{id: 1}, questChanged)
		return append(items, a...), append(delta, b...), code
	})
	if status != proto.StatusCode_StatusCode_Ok {
		delete(bag.WorldDrops, drop.Index)
		return nil, status
	}
	if index == 0 {
		if bag.MonsterZeroDrops == nil {
			bag.MonsterZeroDrops = map[string]uint32{}
			bag.MonsterZeroIDs = map[string]uint32{}
		}
		bag.MonsterZeroDrops[event] = drop.Index
		bag.MonsterZeroIDs[event] = id
	} else {
		if bag.MonsterDrops == nil {
			bag.MonsterDrops = map[uint32]uint32{}
			bag.MonsterIDs = map[uint32]uint32{}
		}
		bag.MonsterDrops[index] = drop.Index
		bag.MonsterIDs[index] = id
	}
	g.notifyDungeonRewards(s, changed)
	g.questNotice(s, questChanged, nil)
	return monsterGroundDrop(drop), 1
}

func (g *Game) worldPickup(s *model.Player, sp *ScenePlayer, index uint32, pick int32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	drop := sp.CurScene.GetTempPack().WorldDrops[index]
	if drop == nil || pick < -1 || pick >= int32(len(drop.Items(proto.PackType_PackType_TempStorageArea))) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	stacks := []model.LifeBalance{}
	gear := []model.EBagItemTag{}
	slots := []int{}
	allGear := drop.Gear()
	total := len(drop.Stacks) + len(allGear)
	for i := 0; i < total; i++ {
		if (pick == -1 || int(pick) == i) && !drop.Selected[i] {
			slots = append(slots, i)
			if i < len(drop.Stacks) {
				stacks = append(stacks, drop.Stacks[i])
			} else {
				gear = append(gear, allGear[i-len(drop.Stacks)])
			}
		}
	}
	if len(slots) == 0 {
		return nil, nil, 1
	}
	if err := model.ValidateGameplayRewardGear(gear); err != nil {
		reportRewardFailure("unclaimed world drop", err)
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	return s.GameplayTransaction(nil, stacks, gear, func() {
		if drop.Selected == nil {
			drop.Selected = map[int]bool{}
		}
		for _, slot := range slots {
			drop.Selected[slot] = true
		}
	})
}

func worldChest(s *model.Player, sp *ScenePlayer, index uint32) *model.TreasureBox {
	if sp == nil || sp.CurScene == nil {
		return nil
	}
	if _, ok := sp.CurScene.(*model.ScenePlayerInfo); !ok {
		return nil
	}
	scene := s.GetSceneModel().GetSceneInfo(sp.CurScene.GetSceneId())
	boxes, err := indexedWorldChests(scene)
	if err != nil {
		return nil
	}
	if box := boxes[index]; box != nil {
		return box
	}
	cfg := gdconf.GetSceneInfo(scene.SceneId)
	if cfg == nil {
		return nil
	}
	for _, known := range cfg.Info.GetCollectionTreasureInfos() {
		if uint32(known.Index) == index {
			box := &model.TreasureBox{BoxId: uint32(known.ID), Index: uint32(known.Index), Type: proto.ETreasureBoxType_ETreasureBoxType_Normal}
			boxes[box.Index] = box
			scene.TreasureBoxs = boxes
			return box
		}
	}
	return nil
}

// Read-only response/dispatch lookup: failed static transactions must not
// create a live scene or chest outside their staged snapshot.
func peekWorldChest(s *model.Player, sp *ScenePlayer, index uint32) *model.TreasureBox {
	if s.Scene == nil || sp == nil || sp.CurScene == nil {
		return nil
	}
	scene := s.Scene.SceneMap[sp.CurScene.GetSceneId()]
	if scene == nil {
		return nil
	}
	for _, box := range scene.TreasureBoxs {
		if box != nil && box.Index == index {
			return box
		}
	}
	return nil
}

func (g *Game) worldChestOpen(s *model.Player, index uint32) proto.StatusCode {
	sp := g.getWordInfo().getScenePlayer(s)
	box := worldChest(s, sp, index)
	if box == nil {
		return proto.StatusCode_StatusCode_BadReq
	}
	now := time.Now()
	expired := box.RefreshExpired(now)
	var nextRefresh int64
	if !dynamicWorldBox(box) {
		var err error
		nextRefresh, err = collectionChestRefreshAt(gdconf.GetCollectionTreasureBoxForBox(box.BoxId), now)
		if err != nil {
			reportRewardFailure("static chest refresh", err)
			return proto.StatusCode_StatusCode_CfgNotFound
		}
	}
	if dynamicWorldBox(box) && expired {
		return proto.StatusCode_StatusCode_BadReq
	}
	if !dynamicWorldBox(box) && expired {
		expired = nextRefresh > 0
	}
	// An imported open box remains already collected until its recorded refresh.
	if box.State == proto.TreasureBoxState_TreasureBoxState_Open && !expired {
		if !dynamicWorldBox(box) && (!box.LocalOpened || box.LootClaimed || box.Loot == nil) {
			return proto.StatusCode_StatusCode_AlreadyGotReward
		}
		return 1
	}
	var stacks []model.LifeBalance
	var gear []model.EBagItemTag
	var err error
	template := gdconf.GetTreasureBoxConfigure(box.BoxId)
	if !dynamicWorldBox(box) && template != nil && template.NewTreasureBoxRewardShowType == 3 {
		var level uint32
		level, err = equipmentRewardPlayerLevel(s)
		if err == nil {
			var specs []gdconf.GameplayReward
			specs, err = gdconf.StaticChestRewardSpecs(sp.CurScene.GetSceneId(), box.Index, box.BoxId, level)
			if err == nil {
				stacks, gear, err = model.PrepareGameplayItems(specs, rand.Int64N)
			}
		}
	} else {
		stacks, gear, err = worldLoot(s, 2)
	}
	if err != nil {
		reportRewardFailure("world/encounter chest", err)
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	prepared := model.NewDungeonDrop(0, stacks, gear)
	if !dynamicWorldBox(box) && !s.ReserveWorldPreview(prepared) {
		return proto.StatusCode_StatusCode_SysErr
	}
	if expired {
		box.NextRefreshTime = 0
	}
	box.Loot = prepared
	box.LocalOpened = true
	box.LootClaimed = false
	box.State = proto.TreasureBoxState_TreasureBoxState_Open
	s.RecordActivityEvent(119, box.BoxId, 1)
	s.RecordActivityEvent(3, sp.CurScene.GetSceneId(), 1)
	if nextRefresh > 0 {
		box.NextRefreshTime = nextRefresh
	}
	if dynamicWorldBox(box) {
		s.SavePlayer()
	}
	return 1
}

func (g *Game) encounterRewardBox(s *model.Player, id uint32) *proto.DynamicTreasureBoxBaseData {
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.CurScene == nil || id == 0 || id > 1000000 {
		return nil
	}
	if _, ok := sp.CurScene.(*model.ScenePlayerInfo); !ok {
		return nil
	}
	index := uint32(0x60000000) + id
	scene := s.GetSceneModel().GetSceneInfo(sp.CurScene.GetSceneId())
	boxes, err := indexedWorldChests(scene)
	if err != nil {
		return nil
	}
	box := boxes[index]
	if box == nil || box.RefreshExpired(time.Now()) {
		box = &model.TreasureBox{Index: index, BoxId: 300000, Type: proto.ETreasureBoxType_ETreasureBoxType_Encounter, NextRefreshTime: time.Now().Add(3 * time.Minute).Unix()}
		boxes[index] = box
		scene.TreasureBoxs = boxes
	}
	return &proto.DynamicTreasureBoxBaseData{Index: index, BoxId: box.BoxId, MaxQuality: 3}
}

func (g *Game) worldChestPickup(s *model.Player, index uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return g.worldChestPickupSelected(s, index, -1, nil)
}

func (g *Game) worldChestPickupSelected(s *model.Player, index uint32, pick int32, committed func([]*proto.ItemDetail)) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	sp := g.getWordInfo().getScenePlayer(s)
	box := worldChest(s, sp, index)
	if box == nil || box.State != proto.TreasureBoxState_TreasureBoxState_Open {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if !box.LocalOpened || box.LootClaimed || box.Loot == nil {
		return nil, nil, 1
	}
	drop := box.Loot
	all := drop.Gear()
	total := len(drop.Stacks) + len(all)
	if pick < -1 || int(pick) >= total {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	var stacks []model.LifeBalance
	var gear []model.EBagItemTag
	var slots []int
	for i := 0; i < total; i++ {
		if (pick == -1 || int(pick) == i) && !drop.Selected[i] && !drop.Discarded[i] {
			slots = append(slots, i)
			if i < len(drop.Stacks) {
				stacks = append(stacks, drop.Stacks[i])
			} else {
				gear = append(gear, all[i-len(drop.Stacks)])
			}
		}
	}
	if len(slots) == 0 {
		return nil, nil, 1
	}
	if err := model.ValidateGameplayRewardGear(gear); err != nil {
		reportRewardFailure("unclaimed world/encounter chest", err)
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	commit := func() {
		if drop.Selected == nil {
			drop.Selected = map[int]bool{}
		}
		for _, i := range slots {
			drop.Selected[i] = true
		}
		complete := true
		for i := 0; i < total; i++ {
			if !drop.Selected[i] && !drop.Discarded[i] {
				complete = false
			}
		}
		box.LootClaimed = complete
	}
	var items, changed []*proto.ItemDetail
	var status proto.StatusCode
	if drop.PersistentWorld && !dynamicWorldBox(box) {
		var gearSlots []uint32
		for _, i := range slots {
			if i >= len(drop.Stacks) {
				gearSlots = append(gearSlots, drop.Slots[i])
			}
		}
		items, changed, status = s.WorldTempTransaction(stacks, gear, gearSlots, commit)
	} else {
		items, changed, status = s.GameplayTransaction(nil, stacks, gear, commit)
	}
	if status == 1 && committed != nil {
		committed(items)
	}
	return items, changed, status
}
