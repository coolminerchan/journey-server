package game

import (
	"encoding/json"
	"fmt"
	"gucooing/lolo/db"
	"time"

	"gucooing/lolo/gdconf"

	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) GatherSceneLimitRecoveryNotice(s *model.Player) {
	notice := &proto.GatherSceneLimitRecoveryNotice{
		Status:            proto.StatusCode_StatusCode_Ok,
		SceneGatherLimits: make([]*proto.SceneGatherLimit, 0),
	}
	defer g.send(s, 0, notice)
	for _, sc := range s.GetSceneModel().GetSceneMap() {
		alg.AddList(&notice.SceneGatherLimits, sc.SceneGatherLimit())
	}
}

func (g *Game) PlayerSceneRecord(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlayerSceneRecordReq)
	rsp := &proto.PlayerSceneRecordRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == proto.StatusCode_StatusCode_Ok {
			g.advanceLoginInventory(s, true, time.Now())
		}
	}()
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil || scenePlayer.CurScene == nil || req.Data == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return
	}
	if scenePlayer.channelInfo == nil {
		if _, dungeon := scenePlayer.CurScene.(*model.SceneDungeon); !dungeon {
			rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
			return
		}
	}

	if charRecorderDataLst := req.Data.CharRecorderDataLst; charRecorderDataLst != nil {
		for _, v := range charRecorderDataLst {
			if v.Rot != nil && v.Pos != nil {
				scenePlayer.CurScene.SetRot(v.Rot)
				scenePlayer.CurScene.SetPos(v.Pos)
			}
		}
	}
	if !scenePlayer.NetFreeze && scenePlayer.channelInfo != nil {
		roomEvent(scenePlayer.channelInfo.addSceneSyncDataChan, &proto.SceneSyncData{
			PlayerId: s.UserId,
			Data:     []*proto.PlayerRecorderData{req.Data},
		}, scenePlayer.channelInfo.collectSync)
	}
}

func (g *Game) SceneProcessList(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.SceneProcessListRsp{
		Status:           proto.StatusCode_StatusCode_Ok,
		SceneProcessList: make([]*proto.SceneProcess, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	rsp.SceneProcessList = s.SceneProcessView()
}

func (g *Game) SendAction(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SendActionReq)
	rsp := &proto.SendActionRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	if cfg := gdconf.GetLifeUtilityConfig(); cfg != nil && cfg.ActionMultiplayer[req.ActionId] != 0 {
		rsp.Status = g.inviteMultiplayerAction(s, req.ActionId, time.Now())
		return
	}
	roomEvent(scenePlayer.channelInfo.actionSyncChan, &ActionSyncCtx{
		ScenePlayer: scenePlayer,
		ActionId:    req.ActionId,
	}, scenePlayer.channelInfo.SendActionNotice)
	s.RecordActivityEvent(126, req.ActionId, 1)
	if cfg := gdconf.GetLifeUtilityConfig(); cfg != nil && cfg.FireSeconds[req.ActionId] == 0 {
		if item := cfg.InteractionItems[req.ActionId]; item != 0 {
			if _, replay := s.LifeActionReplay(msg.PacketId, req); !replay {
				if stock := s.GetItemModel().GetItemBaseInfo(item); stock != nil && stock.Num > 0 {
					s.RecordActivityEvent(165, req.ActionId, 1)
					s.RememberLifeAction(msg.PacketId, req, rsp)
				}
			}
		}
	}
}

func (g *Game) ChangeSceneChannel(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeSceneChannelReq)
	rsp := &proto.ChangeSceneChannelRsp{
		Status:            proto.StatusCode_StatusCode_Ok,
		SceneId:           req.SceneId,
		ChannelId:         0,
		ChannelLabel:      0,
		PasswordAllowTime: 0,
		TargetPlayerId:    0,
	}
	var transfer func()
	var storedWorldGear []*proto.ItemDetail
	defer func() {
		// The client must acknowledge the resolved channel before its scene
		// snapshot can be queued by the destination channel's goroutine.
		g.send(s, msg.PacketId, rsp)
		if transfer != nil {
			g.worldTempStoreNotice(s, storedWorldGear)
			transfer()
		}
	}()

	pos := req.Pos
	rot := req.Rot
	sceneId := req.SceneId
	channelId := req.ChannelLabel
	targetUserID := req.TargetPlayerLabel
	var targetChannel *ChannelInfo

	if archived := model.ArchivedGardenChannel(req.TargetPlayerLabel); req.TargetPlayerLabel != 0 && archived != 0 {
		// The client can discover a saved home through UID search even when its
		// owner is not a local account. No live target avatar is needed there.
		sceneId, channelId, targetUserID = 9999, archived, 0
		if sceneConf := gdconf.GetSceneInfo(sceneId); sceneConf != nil && (pos == nil || rot == nil) {
			// An offline owner has no avatar position to follow. Spawn at the
			// home entrance instead of carrying coordinates from the old map.
			bornPos, bornRot := gdconf.GetSceneInfoRandomBorn(sceneConf.Info.GetBorn())
			pos = gdconf.ConfigVector3ToProtoVector3(bornPos)
			rot = gdconf.ConfigVector4ToProtoVector3(bornRot)
		}
	} else if req.TargetPlayerLabel != 0 { // 传送到好友
		targetUserID = g.resolvePlayerLabel(req.TargetPlayerLabel)
		targetPlayer := g.getWordInfo().getScenePlayerByUserId(targetUserID)
		if targetPlayer == nil || targetPlayer.CurScene == nil ||
			!targetPlayer.Online || targetPlayer.NetFreeze || targetPlayer.Player.NetFreeze {
			rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
			return
		}
		pos = model.CopyVector3(targetPlayer.CurScene.GetPos())
		rot = model.CopyVector3(targetPlayer.CurScene.GetRot())
		sceneId = targetPlayer.CurScene.GetSceneId()
		channelId = targetPlayer.ChannelId
		targetChannel = targetPlayer.channelInfo
	} else { // 切换场景
		if pos == nil && rot == nil {
			sceneConf := gdconf.GetSceneInfo(sceneId)
			if sceneConf != nil {
				posr, rotr := gdconf.GetSceneInfoRandomBorn(sceneConf.Info.GetBorn())
				pos = gdconf.ConfigVector3ToProtoVector3(posr)
				rot = gdconf.ConfigVector4ToProtoVector3(rotr)
			}
		}
	}

	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	if pos == nil {
		pos = model.CopyVector3(scenePlayer.CurScene.GetPos())
	}
	if rot == nil {
		rot = model.CopyVector3(scenePlayer.CurScene.GetRot())
	}
	if sceneId == 0 {
		sceneId = scenePlayer.CurScene.GetSceneId()
	}
	if !s.CanEnterScene(sceneId) {
		rsp.Status = proto.StatusCode_StatusCode_SceneNotUnlock
		return
	}
	if gdconf.GetSceneInfo(sceneId) == nil {
		rsp.Status = proto.StatusCode_StatusCode_SceneChannelNotExist
		return
	}
	sceneInfo, err := g.getWordInfo().getSceneInfo(sceneId)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SceneChannelNotExist
		return
	}
	current := scenePlayer.channelInfo
	if req.TargetPlayerLabel != 0 {
		current = targetChannel
	}
	destination, err := g.requestedSceneChannel(sceneInfo, current, req.ChannelLabel, req.TargetPlayerLabel != 0, channelId)
	if err != nil || destination == nil {
		rsp.Status = proto.StatusCode_StatusCode_SceneChannelNotExist
		return
	}
	if code := g.ensureMapDailyActivation(s, sceneId, time.Now(), true); code != 1 {
		rsp.Status = code
		return
	}
	storedWorldGear, rsp.Status = g.storeWorldTempOnCityEntry(s, destination)
	if rsp.Status != proto.StatusCode_StatusCode_Ok {
		return
	}
	// Constructing ScenePlayerInfo initializes personal scene state. Do it only
	// after the daily activation / safe-city store snapshots have succeeded.
	newCurScene := model.NewScenePlayerInfo(s, new(sceneId), scenePlayer.CurScene.GetTeam(), pos, rot)
	if newCurScene == nil {
		rsp.Status = proto.StatusCode_StatusCode_SceneChannelNotExist
		return
	}
	rsp.SceneId = sceneId
	rsp.ChannelId = destination.ChannelId
	rsp.ChannelLabel = g.channelLabel(sceneId, destination.ChannelId)
	rsp.TargetPlayerId = targetUserID
	transfer = func() {
		changedChannel := scenePlayer.channelInfo != nil && scenePlayer.CurScene != nil &&
			scenePlayer.CurScene.GetSceneId() == sceneId && scenePlayer.channelInfo.ChannelId != destination.ChannelId
		g.toScene(scenePlayer, destination.ChannelId, newCurScene)
		if changedChannel && scenePlayer.channelInfo == destination {
			s.RecordActivityEvent(156, sceneId, 1)
		}
		g.questPositiveEvent(s, questEvent{Kind: 39, Param: sceneId, Scene: sceneId, Amount: 1, Key: fmt.Sprintf("scene/%s/%d", s.LoginUUID, msg.EnsureIngressID())})
	}
}

// 传送到指定场景中
func (g *Game) toScene(s *ScenePlayer, channelId uint32, newCurScene PlayerSceneInterface) {
	if state := g.loginInventories[s.Player]; state != nil {
		state.sceneReady = false
	}
	s.refreshLikeLimit()
	if s.CurScene != nil && s.CurScene.GetSceneId() != newCurScene.GetSceneId() {
		s.CancelFishing()
	}
	oldChannelInfo := s.channelInfo
	newChannelInfo, _ := g.getWordInfo().getChannel(newCurScene.GetSceneId(), channelId)
	if oldChannelInfo != newChannelInfo { // 这里不做异常判断的目的是兼容特殊场景 比如 副本 这种在场景配置中找不到的场景
		log.Game.Debugf("玩家:%v切换到场景%v房间%v",
			s.UserId, newCurScene.GetSceneId(), channelId)
		s.ChannelId = channelId
		s.channelInfo = newChannelInfo
	}
	sameScene := s.CurScene.GetSceneId() == newCurScene.GetSceneId()
	if !sameScene || oldChannelInfo != newChannelInfo {
		s.CancelWorldRuns()
	}
	if !sameScene { // 场景切换。更新场景
		s.LastScene = s.CurScene
		s.CurScene = newCurScene
	} else {
		// Keep scene-owned state (including the temporary bag), while applying
		// a same-map channel transfer or teleport to the friend's position.
		s.CurScene.SetPos(newCurScene.GetPos())
		s.CurScene.SetRot(newCurScene.GetRot())
	}
	if newChannelInfo != nil {
		roomEvent(newChannelInfo.addScenePlayerChan, s, newChannelInfo.enterRoom) // 加入新房间
	}
	if oldChannelInfo != nil && oldChannelInfo != newChannelInfo {
		roomEvent(oldChannelInfo.delScenePlayerChan, s, oldChannelInfo.delPlayer) // 退出旧房间
	}
}

func (g *Game) GenericSceneB(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GenericSceneBReq)
	rsp := &proto.GenericSceneBRsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		GenericMsgId: req.GenericMsgId,
		Params:       make([]*proto.CommonParam, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	h := g.worldTask.Hour()

	for i := int64(0); i < 12; i++ {
		value := (h + i) % 24
		weather := g.worldTask.CalcWeather(g.worldTask.Day(i), value)
		alg.AddList(&rsp.Params, &proto.CommonParam{
			ParamType: proto.CommonParamType_CommonParamType_None,
			IntValue:  value,
			StringValue: func() string {
				if weather == proto.WeatherType_WeatherType_Sunny {
					return ""
				}
				return "1"
			}(),
		})
	}
}

func (g *Game) SceneInterActionPlayStatus(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SceneInterActionPlayStatusReq)
	rsp := &proto.SceneInterActionPlayStatusRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	roomEvent(scenePlayer.channelInfo.interActionSyncChan, &InterActionCtx{
		ScenePlayer:  scenePlayer,
		ActionStatus: req.ActionStatus,
		PushType:     req.PushType,
	}, scenePlayer.channelInfo.SceneInterActionPlayStatusNotice)
}

func (g *Game) GetGardenInfo(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.GetGardenInfoReq)
	rsp := &proto.GetGardenInfoRsp{
		Status:     proto.StatusCode_StatusCode_Ok,
		GardenInfo: nil,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	ownerID := scenePlayer.channelInfo.ChannelId
	var owner *model.Player
	if scenePlayer.channelInfo.channelType == model.ChannelTypePrivate {
		owner = g.GetUser(ownerID)
	}
	if owner == nil && scenePlayer.channelInfo.channelType == model.ChannelTypePrivate && db.IsUserExists(ownerID) {
		if stored, err := db.GetOFGameByUserId(ownerID); err == nil {
			var saved model.Player
			if json.Unmarshal(stored.BinData, &saved) == nil {
				owner = &saved
			}
		}
	}
	rsp.GardenInfo = scenePlayer.channelInfo.sceneGardenData.GardenBaseInfo(owner)
}

func (g *Game) HandingFurniture(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.HandingFurnitureReq)
	if sp := g.getWordInfo().getScenePlayer(s); sp != nil && sp.channelInfo != nil {
		sp.studioHolding = true
	}
	rsp := &proto.HandingFurnitureRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		FurnitureId: model.NextFurnitureId(),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) PlaceFurniture(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlaceFurnitureReq)
	rsp := &proto.PlaceFurnitureRsp{
		Status:               proto.StatusCode_StatusCode_Ok,
		FurnitureDetailsInfo: nil,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	newFurniture := scenePlayer.channelInfo.ChannelId == s.UserId && scenePlayer.channelInfo.sceneGardenData != nil && scenePlayer.channelInfo.sceneGardenData.GardenFurnitureInfoMap[req.FurnitureId] == nil
	if newFurniture {
		// 如果是自己的房间
		ok := s.GetItemModel().CheckFurnitureItem(req.FurnitureItemId)
		if !ok {
			rsp.Status = proto.StatusCode_StatusCode_FurnitureNumLimit
			return
		}
	}
	info := &proto.FurnitureDetailsInfo{
		FurnitureId:     req.FurnitureId,
		FurnitureItemId: req.FurnitureItemId,
		Pos:             req.Pos,
		Rotation:        req.Rot,
		LayerNum:        req.LayerNum,
	}
	scenePlayer.channelInfo.dispatchGarden(&rsp.Status, &SceneGardenFurnitureCtx{
		Remove:        false,
		ScenePlayer:   scenePlayer,
		FurnitureInfo: info,
		FurnitureId:   req.FurnitureId,
	})

	if rsp.Status == 1 {
		rsp.FurnitureDetailsInfo = info
		if newFurniture {
			s.RecordActivityEvent(129, req.FurnitureItemId, 1)
		}
		scenePlayer.studioHolding = false
	}
}

func (g *Game) TakeOutHandingFurniture(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TakeOutHandingFurnitureReq)
	rsp := &proto.TakeOutHandingFurnitureRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		FurnitureId: req.FurnitureId,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	scenePlayer.channelInfo.dispatchGarden(&rsp.Status, &SceneGardenFurnitureCtx{
		Remove:      true,
		ScenePlayer: scenePlayer,
		FurnitureId: req.FurnitureId,
	})
	if rsp.Status == proto.StatusCode_StatusCode_Ok {
		scenePlayer.studioHolding = false
	}
}

func (g *Game) TakeOutFurniture(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TakeOutFurnitureReq)
	if sp := g.getWordInfo().getScenePlayer(s); sp != nil && sp.channelInfo != nil {
		sp.studioHolding = !req.IsPutInPackage
	}
	rsp := &proto.TakeOutFurnitureRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		FurnitureId: req.FurnitureId,
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) SceneSitChair(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SceneSitChairReq)
	rsp := &proto.SceneSitChairRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		PlayerId: s.UserId,
		ChairId:  req.ChairId,
		SeatId:   req.SeatId,
		IsSit:    req.IsSit,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	if req.IsSit && !scenePlayer.channelInfo.seatAvailable(s.UserId, int64(req.ChairId), req.SeatId) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	roomEvent(scenePlayer.channelInfo.chairSyncChan, &ChairSyncCtx{
		SyncMsg:  rsp,
		PlayerId: s.UserId,
		ChairId:  req.ChairId,
		SeatId:   req.SeatId,
		IsSit:    req.IsSit,
	}, scenePlayer.channelInfo.SceneChairSync)
}

func (g *Game) SceneSitVehicle(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SceneSitVehicleReq)
	rsp := &proto.SceneSitVehicleRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		PlayerId: s.UserId,
		ChairId:  req.ChairId,
		SeatId:   req.SeatId,
		IsSit:    req.IsSit,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	if req.IsSit && !scenePlayer.channelInfo.seatAvailable(s.UserId, int64(req.ChairId), req.SeatId) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	roomEvent(scenePlayer.channelInfo.chairSyncChan, &ChairSyncCtx{
		SyncMsg:  rsp,
		PlayerId: s.UserId,
		ChairId:  int64(req.ChairId),
		SeatId:   req.SeatId,
		IsSit:    req.IsSit,
	}, scenePlayer.channelInfo.SceneChairSync)
}

func (g *Game) ChangeMusicalItem(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeMusicalItemReq)
	rsp := &proto.ChangeMusicalItemRsp{
		Status:                proto.StatusCode_StatusCode_Ok,
		Source:                req.Source,
		MusicalItemInstanceId: req.MusicalItemInstanceId,
		MusicalItemId:         uint32(req.MusicalItemInstanceId),
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	scenePlayer.MusicalItemId = uint32(req.MusicalItemInstanceId)
	scenePlayer.MusicalItemInstanceId = req.MusicalItemInstanceId
	scenePlayer.MusicalItemSource = req.Source
	roomEvent(scenePlayer.channelInfo.serverSceneSyncChan, &ServerSceneSyncCtx{
		ScenePlayer: scenePlayer,
		ActionType:  proto.SceneActionType_SceneActionType_UpdateMusicalItem,
	}, scenePlayer.channelInfo.serverSceneSync)
}

func (g *Game) PlayMusicNote(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlayMusicNoteReq)
	rsp := &proto.PlayMusicNoteRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		PlayerId:    s.UserId,
		MusicNoteId: req.MusicNoteId,
		StartTime:   time.Now().UnixMilli(),
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	info := &proto.PlayingMusicNote{
		MusicNoteId: rsp.MusicNoteId,
		StartTime:   rsp.StartTime,
	}
	if req.MusicNoteId != 0 {
		info.MusicNoteId = req.MusicNoteId
		info.StartTime = rsp.StartTime
	}
	scenePlayer.PlayingMusicNote = info
	roomEvent(scenePlayer.channelInfo.serverSceneSyncChan, &ServerSceneSyncCtx{
		ScenePlayer: scenePlayer,
		ActionType:  proto.SceneActionType_SceneActionType_UpdateMusicalItem,
	}, scenePlayer.channelInfo.serverSceneSync)
}

func (g *Game) AreaClose(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AreaCloseReq)
	rsp := &proto.AreaCloseRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	scene := g.worldHistoryScene(s)
	c := gdconf.GetMapEvents()
	if scene == 0 || c == nil || !c.Areas[scene][req.AreaId] {
		return
	}
	_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		info := p.GetSceneModel().GetSceneInfo(scene)
		area := info.AreaRecord(req.AreaId)
		if area == nil {
			return nil, nil, proto.StatusCode_StatusCode_AreaNotUnlock
		}
		area.AreaState = proto.AreaState_AreaState_Close
		info.GetAreaDatas()[req.AreaId] = area
		return nil, nil, 1
	})
	if rsp.Status == 1 {
		rsp.Area = deviceData(scene, s.GetSceneModel().GetSceneInfo(scene).AreaDatas[req.AreaId])
	}
}

func (g *Game) AreaUnlock(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AreaUnlockReq)
	rsp := &proto.AreaUnlockRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Area:   nil,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	scene := g.worldHistoryScene(s)
	catalog := gdconf.GetMapEvents()
	if catalog == nil || scene == 0 || !catalog.Areas[scene][req.AreaId] || catalog.AreaUnlock[req.AreaId] != 0 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	changed := map[uint32]bool{}
	_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		info := p.GetSceneModel().GetSceneInfo(scene)
		area := info.AreaRecord(req.AreaId)
		previous := area != nil && area.AreaState == proto.AreaState_AreaState_Unlock
		if ledger := p.SceneCompletions[scene]; ledger != nil && ledger.Categories[12][req.AreaId] {
			previous = true
		}
		for _, source := range info.Captured.GetAreas() {
			if source != nil && source.AreaId == req.AreaId && source.AreaState == proto.AreaState_AreaState_Unlock {
				previous = true
				break
			}
		}
		if area == nil {
			area = &model.AreaData{AreaId: req.AreaId, Level: 1}
		}
		area.AreaState = proto.AreaState_AreaState_Unlock
		info.GetAreaDatas()[req.AreaId] = area
		p.RecordSceneCompletion(scene, 12, req.AreaId, previous)
		if !previous {
			p.RecordActivityEvent(99, scene, 1)
			p.RecordActivityEvent(139, scene, 1)
		}
		return refreshQuestFacts(p, scene, changed)
	})
	rsp.Status = status
	if status == 1 {
		rsp.Area = deviceData(scene, s.GetSceneModel().GetSceneInfo(scene).GetAreaDatas()[req.AreaId])
		g.questNotice(s, changed, notice)
		if len(changed) == 0 {
			g.sendSceneFlagChanges(s)
		}
	}
}
