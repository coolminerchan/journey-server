package game

import (
	"math/rand/v2"
	"slices"
	"time"

	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) GetCollectItemIds(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.GetCollectItemIdsReq)
	rsp := &proto.GetCollectItemIdsRsp{
		Status:  proto.StatusCode_StatusCode_Ok,
		ItemIds: make([]uint32, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	rsp.ItemIds = s.CollectedItemIDs()
}

func (g *Game) Collecting(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CollectingReq)
	rsp := &proto.CollectingRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		Collections: make([]*proto.CollectionData, 0),
		Items:       make([]*proto.ItemDetail, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	conf := gdconf.GetCollectionItem(req.ItemId)
	if conf == nil || scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	if known, allowed := gdconf.CollectionLocation(scenePlayer.CurScene.GetSceneId(), req.ItemId); known && !allowed {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	info := s.GetSceneModel().GetSceneInfo(scenePlayer.CurScene.GetSceneId()).
		GetCollectionInfo(proto.ECollectionType(conf.NewCollectionType))
	if info == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}

	if previous := info.ItemMap[req.ItemId]; previous != nil {
		rsp.Status = proto.StatusCode_StatusCode_AlreadyGotReward
		return
	}

	firstGlobal := !slices.Contains(s.CollectedItemIDs(), req.ItemId)
	manual := false
	if slices.Contains([]int32{1, 2, 3, 6}, conf.NewCollectionType) && len(gdconf.GetCollectionReward(conf)) > 0 {
		manual = true
	}
	rewards := []gdconf.ActivityReward{}
	if conf.ItemID > 0 {
		rewards = append(rewards, gdconf.ActivityReward{ItemID: uint32(conf.ItemID), ItemNum: 1})
	}
	if !manual {
		for _, row := range gdconf.GetCollectionReward(conf) {
			if row.ItemMinCount <= 0 || row.ItemMaxCount < row.ItemMinCount {
				rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
				return
			}
			n := int64(row.ItemMinCount)
			if row.ItemMaxCount > row.ItemMinCount {
				n += rand.Int64N(int64(row.ItemMaxCount-row.ItemMinCount) + 1)
			}
			rewards = append(rewards, gdconf.ActivityReward{ItemID: uint32(row.ItemID), ItemNum: n})
		}
	}
	var changed []*proto.ItemDetail
	questChanged := map[uint32]bool{}
	scene := scenePlayer.CurScene.GetSceneId()
	rsp.Items, changed, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		items, delta, code := p.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
			col := p.GetSceneModel().GetSceneInfo(scene).GetCollectionInfo(proto.ECollectionType(conf.NewCollectionType))
			if col.ItemMap[req.ItemId] != nil {
				return proto.StatusCode_StatusCode_AlreadyGotReward
			}
			status := proto.RewardStatus_RewardStatus_Reward
			if manual {
				status = proto.RewardStatus_RewardStatus_NotReward
			}
			col.ItemMap[req.ItemId] = &model.PBCollectionRewardData{ItemId: req.ItemId, Status: status}
			col.Advance(scene)
			p.RecordCollectedIDs(req.ItemId)
			if firstGlobal {
				if condition, ok := map[int32]int32{1: 91, 2: 98, 3: 94, 4: 93, 5: 100, 6: 92, 7: 97, 8: 95, 9: 97}[conf.NewCollectionType]; ok {
					p.RecordActivityEvent(condition, scene, 1)
				}
				p.RecordActivityEvent(83, req.ItemId, 1)
				if conf.NewCollectionType == 5 {
					p.RecordActivityEvent(141, req.ItemId, 1)
				}
			}
			return 1
		})
		if code != 1 {
			return nil, nil, code
		}
		if kind, ok := map[int32]int32{1: 6, 2: 1, 3: 7, 4: 8, 5: 9, 6: 5, 7: 4, 8: 3, 9: 13}[conf.NewCollectionType]; ok {
			p.RecordSceneCompletion(scene, kind, req.ItemId, !firstGlobal)
		}
		a, b, code := refreshQuestFacts(p, scene, questChanged)
		return append(items, a...), append(delta, b...), code
	})
	if rsp.Status != 1 {
		return
	}
	info = s.GetSceneModel().GetSceneInfo(scene).GetCollectionInfo(proto.ECollectionType(conf.NewCollectionType))
	rsp.Collections = append(rsp.Collections, &proto.CollectionData{Type: uint32(conf.NewCollectionType), Level: info.Level, Exp: info.Exp, ItemMap: map[uint32]*proto.PBCollectionRewardData{req.ItemId: info.ItemMap[req.ItemId].PBCollectionRewardData()}})
	s.SetActiveTime()
	g.PackNoticeByItems(s, changed)
	g.questNotice(s, questChanged, nil)

}

func (g *Game) CollectionReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CollectionRewardReq)
	rsp := &proto.CollectionRewardRsp{
		Status:               proto.StatusCode_StatusCode_Ok,
		CollectionRewardData: nil,
		Items:                make([]*proto.ItemDetail, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	conf := gdconf.GetCollectionItem(req.ItemId)
	if conf == nil || scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	info := s.GetSceneModel().GetSceneInfo(scenePlayer.CurScene.GetSceneId()).
		GetCollectionInfo(proto.ECollectionType(conf.NewCollectionType))
	if info == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}

	itemInfo := info.ItemMap[req.ItemId]
	if itemInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	if itemInfo.Status == proto.RewardStatus_RewardStatus_Reward {
		rsp.CollectionRewardData = itemInfo.PBCollectionRewardData()
		return
	}
	rewards := []gdconf.ActivityReward{}
	for _, row := range gdconf.GetCollectionReward(conf) {
		if row == nil || row.ItemMinCount < 0 || row.ItemMaxCount < row.ItemMinCount {
			rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
			return
		}
		n := int64(row.ItemMinCount)
		if row.ItemMaxCount > row.ItemMinCount {
			n += rand.Int64N(int64(row.ItemMaxCount-row.ItemMinCount) + 1)
		}
		if n > 0 {
			rewards = append(rewards, gdconf.ActivityReward{ItemID: uint32(row.ItemID), ItemNum: n})
		}
	}
	// RelateID is a presentation table key, never an inventory item or tape sound.

	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
		target := p.GetSceneModel().GetSceneInfo(scenePlayer.CurScene.GetSceneId()).GetCollectionInfo(proto.ECollectionType(conf.NewCollectionType)).ItemMap[req.ItemId]
		if target == nil || target.Status != proto.RewardStatus_RewardStatus_NotReward {
			return proto.StatusCode_StatusCode_BadReq
		}
		target.Status = proto.RewardStatus_RewardStatus_Reward
		return proto.StatusCode_StatusCode_Ok
	})
	if rsp.Status == 1 {
		rsp.CollectionRewardData = s.GetSceneModel().GetSceneInfo(scenePlayer.CurScene.GetSceneId()).GetCollectionInfo(proto.ECollectionType(conf.NewCollectionType)).ItemMap[req.ItemId].PBCollectionRewardData()
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}

}

func (g *Game) Gather(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GatherReq)
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, &proto.GatherRsp{Status: proto.StatusCode_StatusCode_BadReq})
		}
		return
	}
	rsp := &proto.GatherRsp{
		Status:           proto.StatusCode_StatusCode_Ok,
		Index:            req.GetGatherItem().GetIndex(),
		Items:            make([]*proto.ItemDetail, 0),
		GroupGatherLimit: new(proto.GroupGatherLimit),
		SceneGatherLimit: new(proto.SceneGatherLimit),
		ItemLevel:        0,
	}
	defer g.send(s, msg.PacketId, rsp)
	if req.GatherItem == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	if scenePlayer.CurScene == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	sceneID := scenePlayer.CurScene.GetSceneId()
	scene := gdconf.GetSceneInfo(sceneID)
	if scene == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	conf := scene.GatherPointInfo(req.GetGatherItem().GetIndex())
	if conf == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	gatherConf := gdconf.GetGatherConfigure(uint32(conf.GetGatherID()))
	rewardConf := gdconf.GetGatherRewardConfigure(req.GetGatherItem().GetReward())
	if gatherConf == nil || rewardConf == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	var t uint32
	matched := false
	rewards := make([]*excel.GatherRewardGroupInfo, 0)
	for _, info := range gatherConf.GatherGroupInfo {
		if info.Reward == req.GetGatherItem().GetReward() {
			t = uint32(info.NewGatherType)
			matched = true
			break
		}
	}
	if !matched {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	for _, info := range rewardConf.GetGatherRewardGroupInfo() {
		if info.Lucky == req.GetGatherItem().GetIsLucky() {
			alg.AddList(&rewards, info)
		}
	}

	grants := []gdconf.ActivityReward{}
	counts := map[uint32]uint32{}
	for _, reward := range rewards {
		if reward.ItemID <= 0 || reward.Count <= 0 || uint64(counts[uint32(reward.ItemID)])+uint64(reward.Count) > uint64(^uint32(0)) {
			rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
			return
		}
		counts[uint32(reward.ItemID)] += uint32(reward.Count)
		grants = append(grants, gdconf.ActivityReward{ItemID: uint32(reward.ItemID), ItemNum: int64(reward.Count)})
	}
	if len(grants) == 0 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	questChanged := map[uint32]bool{}
	var packItems []*proto.ItemDetail
	rsp.Items, packItems, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		items, delta, code := p.ActivityTransaction(nil, grants, func(p *model.Player) proto.StatusCode {
			limit := p.GetSceneModel().GetSceneInfo(sceneID).GetGatherLimit(t)
			if limit.GatherNum == ^uint32(0) {
				return proto.StatusCode_StatusCode_SysErr
			}
			limit.GatherNum++
			if condition, ok := map[uint32]int32{0: 107, 1: 110, 2: 109, 3: 108, 4: 111}[t]; ok {
				p.RecordActivityEvent(condition, sceneID, 1)
			}
			if condition, ok := map[uint32]int32{0: 61, 1: 62, 2: 63, 3: 64, 4: 65, 5: 66}[t]; ok {
				p.RecordActivityEvent(condition, 0, 1)
				if t == 5 {
					p.RecordActivityEvent(76, 0, 1)
				}
			}
			return proto.StatusCode_StatusCode_Ok
		})
		if code != 1 {
			return nil, nil, code
		}
		if condition, ok := map[uint32]int32{0: 67, 3: 70, 5: 72}[t]; ok {
			a, b, status := delegateGains(p, condition, counts, questChanged)
			if status != 1 {
				return nil, nil, status
			}
			items = append(items, a...)
			delta = append(delta, b...)
		}
		return items, delta, proto.StatusCode_StatusCode_Ok
	})
	if rsp.Status != 1 {
		return
	}
	sceneInfo := s.GetSceneModel().GetSceneInfo(sceneID)
	info := sceneInfo.GetGatherLimit(t)
	rsp.SceneGatherLimit = sceneInfo.SceneGatherLimit()
	rsp.GroupGatherLimit.GatherLimit = info.GatherLimit()
	s.RememberLifeAction(msg.PacketId, req, rsp)
	g.PackNoticeByItems(s, packItems)
	g.questNotice(s, questChanged, nil)
}

func (g *Game) TreasureBoxOpen(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TreasureBoxOpenReq)
	rsp := &proto.TreasureBoxOpenRsp{
		Status:          proto.StatusCode_StatusCode_Ok,
		Items:           make([]*proto.ItemDetail, 0),
		NextRefreshTime: 0,
	}
	refreshStatic := false
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == 1 && req.GetLocType() == proto.TreasureBoxLocType_TreasureBoxLocType_Dungeon {
			g.dungeonTaskNotice(s)
		}
		if refreshStatic {
			g.refreshStaticChestState(s)
		}
	}()

	if req.GetLocType() == proto.TreasureBoxLocType_TreasureBoxLocType_Dungeon {
		rsp.Items, rsp.Status = g.dungeonBoxOpen(s, req.TreasureBoxIndex)
	} else if req.GetLocType() == proto.TreasureBoxLocType_TreasureBoxLocType_Scene {
		if req.BoxType == proto.TreasureBoxType_TreasureBoxType_Dynamic {
			rsp.Items, rsp.Status = g.openDynamicWorldBox(s, req.TreasureBoxIndex)
			if box := worldChest(s, g.getWordInfo().getScenePlayer(s), req.TreasureBoxIndex); box != nil {
				rsp.NextRefreshTime = box.RefreshMillis()
			}
			return
		}
		if req.BoxType != proto.TreasureBoxType_TreasureBoxType_Static || req.TreasureBoxIndex >= 0x60000000 && req.TreasureBoxIndex < 0x70000000 {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			return
		}
		rsp.Items, rsp.Status = g.openStaticWorldBox(s, req.TreasureBoxIndex)
		if box := peekWorldChest(s, g.getWordInfo().getScenePlayer(s), req.TreasureBoxIndex); box != nil {
			rsp.NextRefreshTime = box.RefreshMillis()
			refreshStatic = box.State == proto.TreasureBoxState_TreasureBoxState_Open && (!box.LocalOpened || box.LootClaimed || box.Loot == nil)
		}
	} else {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
	}
}

func (g *Game) TreasureBoxPickup(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TreasureBoxPickupReq)
	rsp := &proto.TreasureBoxPickupRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Items:  make([]*proto.ItemDetail, 0),
	}
	refreshStatic := false
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == 1 && req.GetLocType() == proto.TreasureBoxLocType_TreasureBoxLocType_Dungeon {
			g.dungeonTaskNotice(s)
		}
		if refreshStatic {
			g.refreshStaticChestState(s)
		}
	}()

	if req.GetLocType() == proto.TreasureBoxLocType_TreasureBoxLocType_Dungeon {
		rsp.Items, rsp.Status = g.dungeonBoxPickupSelected(s, req.BoxIndex, req.PickIndex, msg.PacketId)
	} else if req.GetLocType() == proto.TreasureBoxLocType_TreasureBoxLocType_Scene {
		var changed []*proto.ItemDetail
		if req.BoxType == proto.TreasureBoxType_TreasureBoxType_Dynamic {
			rsp.Items, changed, rsp.Status = g.pickupDynamicWorldBox(s, req.BoxIndex, req.PickIndex, msg.PacketId)
		} else if req.BoxType == proto.TreasureBoxType_TreasureBoxType_Static && !(req.BoxIndex >= 0x60000000 && req.BoxIndex < 0x70000000) {
			rsp.Items, changed, rsp.Status = g.pickupStaticWorldBox(s, req.BoxIndex, req.PickIndex, msg.PacketId)
			if box := peekWorldChest(s, g.getWordInfo().getScenePlayer(s), req.BoxIndex); box != nil {
				refreshStatic = box.State == proto.TreasureBoxState_TreasureBoxState_Open && (!box.LocalOpened || box.LootClaimed || box.Loot == nil)
			}
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
		}
		if changed != nil {
			g.notifyDungeonRewards(s, changed)
		}
	} else {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
	}
}

func (g *Game) GetCollectMoonInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetCollectMoonInfoReq)
	rsp := &proto.GetCollectMoonInfoRsp{
		Status:           proto.StatusCode_StatusCode_Ok,
		SceneId:          req.SceneId,
		CollectedMoonIds: make([]uint32, 0),
		EmotionMoons:     make([]*proto.EmotionMoonInfo, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	info := s.GetSceneModel().GetSceneInfo(req.SceneId).
		GetCollectionInfo(proto.ECollectionType_ECollectionType_CollectMoonPiece)
	if info == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	rsp.CollectedMoonIds = info.CollectedMoonIds
	if s.Progress != nil {
		if observed := s.Progress.Moons[req.SceneId]; observed != nil {
			rsp.EmotionMoons = observed.EmotionMoons
		}
	}
}

func (g *Game) CollectMoon(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CollectMoonReq)
	rsp := &proto.CollectMoonRsp{
		Status:  proto.StatusCode_StatusCode_BadReq,
		MoonId:  req.MoonId,
		Rewards: make([]*proto.ItemDetail, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	if msg.PacketId != 0 {
		if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
			if value, ok := cached.(*proto.CollectMoonRsp); ok {
				restoreReply(rsp, value)
			}
			return
		}
	}
	scene := g.worldHistoryScene(s)
	conf := gdconf.GetCollectionItem(req.MoonId)
	if scene == 0 || conf == nil || conf.NewCollectionType != int32(proto.ECollectionType_ECollectionType_CollectMoonPiece) || !gdconf.MoonCollectionLocation(scene, req.MoonId) {
		return
	}
	var notice []*proto.ItemDetail
	rsp.Rewards, notice, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		info := p.GetSceneModel().GetSceneInfo(scene).GetCollectionInfo(proto.ECollectionType_ECollectionType_CollectMoonPiece)
		world := p.WorldHistory()
		// Preserve every older form of observed collection. This change does
		// not retrospectively pay points already recorded through another path.
		if slices.Contains(world.MoonIDs, req.MoonId) || slices.Contains(world.CollectedIDs, req.MoonId) || slices.Contains(info.CollectedMoonIds, req.MoonId) || info.ItemMap[req.MoonId] != nil {
			return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
		}
		if code := p.ActivateRandomTasksAt(time.Now()); code != 1 {
			return nil, nil, code
		}
		return p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: 124, ItemNum: 5}}, func(q *model.Player) proto.StatusCode {
			collection := q.GetSceneModel().GetSceneInfo(scene).GetCollectionInfo(proto.ECollectionType_ECollectionType_CollectMoonPiece)
			collection.PreserveMoonHistory = true
			collection.CollectedMoonIds = append(collection.CollectedMoonIds, req.MoonId)
			q.RecordMoonID(req.MoonId)
			return 1
		})
	})
	if rsp.Status == 1 {
		if msg.PacketId != 0 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.PackNoticeByItems(s, notice)
		g.randomTaskNotice(s, time.Now(), true)
	}
}
