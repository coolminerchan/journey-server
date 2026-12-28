package game

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"reflect"
	"time"
)

func (g *Game) BattleEncounterInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BattleEncounterInfoReq)
	rsp := &proto.BattleEncounterInfoRsp{
		Status:     proto.StatusCode_StatusCode_Ok,
		Encounters: make([]*proto.BattleEncounterData, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	scene := g.worldHistoryScene(s)
	catalog := gdconf.GetMapEvents()
	if scene == 0 || catalog == nil || len(req.EncounterIds) > 512 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	for _, id := range req.EncounterIds {
		if !catalog.EncounterIDs[id] {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			return
		}
	}
	for _, encounterId := range req.EncounterIds {
		row := &proto.BattleEncounterData{
			BattleId: encounterId,
			State:    proto.BattleState_BattleState_Start,
			BoxId:    300000,
		}
		if source := s.GetSceneModel().GetSceneInfo(scene).Captured; source != nil {
			for _, old := range source.EncounterData {
				if old.BattleId == encounterId {
					row = pb.Clone(old).(*proto.BattleEncounterData)
				}
			}
		}
		if s.WorldRunActive(fmt.Sprintf("encounter/%d/%d", scene, encounterId)) {
			row.State = 0
		}
		alg.AddList(&rsp.Encounters, row)
	}
}

func (g *Game) BattleEncounterStateUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BattleEncounterStateUpdateReq)
	rsp := &proto.BattleEncounterStateUpdateRsp{
		Status:                     proto.StatusCode_StatusCode_BadReq,
		Encounter:                  nil,
		DynamicTreasureBoxBaseInfo: nil,
	}
	defer g.send(s, msg.PacketId, rsp)
	if scene := g.worldHistoryScene(s); scene != 0 {
		c := gdconf.GetMapEvents()
		if c == nil || !c.EncounterIDs[req.EncounterId] {
			return
		}
		if _, known := proto.BattleState_name[int32(req.BattleState)]; !known {
			return
		}
		key := fmt.Sprintf("encounter/%d/%d", scene, req.EncounterId)
		if req.BattleState != 0 && !s.WorldRunActive(key) {
			return
		}
		changed := map[uint32]bool{}
		_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			info := p.GetSceneModel().GetSceneInfo(scene)
			if info.Captured == nil {
				info.Captured = &proto.SceneData{SceneId: scene}
			}
			found := false
			previousDone := false
			for _, old := range info.Captured.EncounterData {
				if old.BattleId == req.EncounterId {
					found = true
					previousDone = previousDone || old.State == 1
					if old.State != 1 {
						old.State = req.BattleState
					}
				}
			}
			if !found {
				info.Captured.EncounterData = append(info.Captured.EncounterData, &proto.BattleEncounterData{BattleId: req.EncounterId, State: req.BattleState, BoxId: 300000})
			}
			if req.BattleState == 1 {
				rsp.DynamicTreasureBoxBaseInfo = g.encounterRewardBox(p, req.EncounterId)
				if rsp.DynamicTreasureBoxBaseInfo == nil {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				p.RecordPartyVictory()
				if !previousDone {
					p.RecordActivityEvent(103, scene, 1)
					p.RecordActivityEvent(115, scene, 1)
				}
				return applyQuestEvent(p, questEvent{Kind: 45, Param: req.EncounterId, Scene: scene, Amount: 1, Key: fmt.Sprintf("encounter/%s/%d", s.LoginUUID, msg.EnsureIngressID())}, changed)
			}
			return nil, nil, 1
		})
		rsp.Status = status
		if status != 1 {
			rsp.DynamicTreasureBoxBaseInfo = nil
			return
		}
		if !s.WorldTransition(key, req.BattleState) {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			return
		}
		g.questNotice(s, changed, notice)
	} else {
		if _, _, run := g.dungeonContext(s); run == nil {
			return
		}
		g.dungeonBattleState(s, req.BattleState)
		rsp.Status = 1
	}
	rsp.Encounter = &proto.BattleEncounterData{
		BattleId: req.EncounterId,
		State:    req.BattleState,
		BoxId:    300000,
	}
}

func (g *Game) FlagBattleStateUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FlagBattleStateUpdateReq)
	rsp := &proto.FlagBattleStateUpdateRsp{
		Status:                     proto.StatusCode_StatusCode_Ok,
		BattleData:                 nil,
		DynamicTreasureBoxBaseInfo: new(proto.DynamicTreasureBoxBaseData),
	}
	defer g.send(s, msg.PacketId, rsp)
	sceneID := g.worldHistoryScene(s)
	if sceneID == 0 {
		if player := g.getWordInfo().getScenePlayer(s); player != nil {
			if _, inside := player.CurScene.(*model.SceneDungeon); inside {
				g.dungeonBattleState(s, req.BattleState)
				rsp.BattleData = &proto.FlagBattleData{BattleId: req.BattleId, State: req.BattleState, Type: req.MissionType}
				return
			}
		}
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("flag transition rejected: scene=%d battle_id=%d mission_type=%d state=%d reason=not-in-world-scene", sceneID, req.BattleId, req.MissionType, req.BattleState)
		return
	}
	if code := g.ensureMapDailyActivation(s, sceneID, time.Now(), true); code != 1 {
		rsp.Status = code
		return
	}
	valid := false
	for _, row := range gdconf.GetSceneFlagConfigure(sceneID) {
		for _, part := range row.FlagGroupInfo {
			if uint32(part.RelationID) == req.BattleId && uint32(part.NewMissionType) == uint32(req.MissionType) && part.IsItemUnlock && s.FlagAvailable(sceneID, uint32(row.ID)) {
				valid = true
			}
		}
	}
	if !valid {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		log.Game.Warnf("flag transition rejected: scene=%d battle_id=%d mission_type=%d state=%d reason=config-identity-mismatch", sceneID, req.BattleId, req.MissionType, req.BattleState)
		return
	}
	key := fmt.Sprintf("flag/%d/%d/%d", sceneID, req.MissionType, req.BattleId)
	_, knownState := proto.BattleState_name[int32(req.BattleState)]
	if !knownState || req.BattleState != proto.BattleState_BattleState_Start && !s.WorldRunActive(key) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		log.Game.Warnf("flag transition rejected: scene=%d battle_id=%d mission_type=%d state=%d reason=invalid-or-unstarted-transition", sceneID, req.BattleId, req.MissionType, req.BattleState)
		return
	}

	var flag *proto.FlagBattleData
	questChanged := map[uint32]bool{}
	_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		flag = &proto.FlagBattleData{
			BattleId:    req.BattleId,
			State:       req.BattleState,
			Type:        req.MissionType,
			FinishTimes: 0,
			VoiceId:     0,
		}
		if req.BattleState == proto.BattleState_BattleState_Finish {
			if req.MissionType == 0 || req.MissionType == 2 || req.MissionType == 3 || req.MissionType == 4 {
				p.RecordPartyVictory()
			}
			flag.FinishTimes = 1
			previousDone := false
			for _, old := range p.GetSceneModel().GetSceneInfo(sceneID).Captured.GetFlags() {
				if old.BattleId == req.BattleId && old.Type == req.MissionType {
					previousDone = old.State == 1 || old.FinishTimes > 0
					flag.FinishTimes = old.FinishTimes
					if flag.FinishTimes < ^uint32(0) {
						flag.FinishTimes++
					}
				}
			}
			if kind, ok := map[proto.EMissionType]int32{0: 2, 1: 0, 3: 11, 4: 10}[req.MissionType]; ok {
				p.RecordSceneCompletion(sceneID, kind, req.BattleId, previousDone)
			}
		}
		p.MergeFlag(sceneID, flag)
		if req.BattleState == proto.BattleState_BattleState_Finish && flag.FinishTimes == 1 {
			if flag.Type == 1 {
				p.RecordActivityEvent(96, sceneID, 1)
				p.RecordActivityEvent(142, sceneID, 1)
			} else if flag.Type == 0 {
				p.RecordActivityEvent(103, sceneID, 1)
				p.RecordActivityEvent(115, sceneID, 1)
			}
		}
		for _, row := range p.GetSceneModel().GetSceneInfo(sceneID).Captured.Flags {
			if row.BattleId == req.BattleId && row.Type == req.MissionType {
				// Persistent history retains earlier success. The client's current
				// mission callback still needs the requested run transition (not an
				// old Finish when it has just sent Start).
				flag = pb.Clone(row).(*proto.FlagBattleData)
				flag.State = req.BattleState
			}
		}
		if req.BattleState == proto.BattleState_BattleState_Finish {
			a, b, code := applyQuestEvent(p, questEvent{Kind: 4, Param: req.BattleId, Scene: sceneID, Amount: 1, Key: fmt.Sprintf("flag/%s/%d", s.LoginUUID, msg.EnsureIngressID())}, questChanged)
			if code != 1 {
				return nil, nil, code
			}
			c, d, code := refreshQuestFacts(p, sceneID, questChanged)
			return append(a, c...), append(b, d...), code
		}
		return nil, nil, 1
	})
	if status != 1 {
		rsp.Status = status
		return
	}
	if !s.WorldTransition(key, req.BattleState) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	rsp.BattleData = flag
	g.questNotice(s, questChanged, notice)
}

func (g *Game) MonsterDead(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MonsterDeadReq)
	rsp := &proto.MonsterDeadRsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		MonsterIndex: req.MonsterIndex,
		DropItem:     nil,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == 1 {
			g.dungeonTaskNotice(s)
		}
	}()

	cfg := gdconf.GetMonsterCharacterConfigure(req.MonsterId)
	if cfg == nil {
		return
	}

	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return
	}
	switch ty := scenePlayer.CurScene.(type) {
	case *model.ScenePlayerInfo: // 普通场景
		rsp.DropItem, rsp.Status = g.worldMonsterDead(s, scenePlayer, req.MonsterIndex, req.MonsterId, cfg.NewTag, uint64(msg.PacketId), msg.EnsureIngressID())
	case *model.SceneDungeon: // 副本
		rsp.DropItem, rsp.Status = g.dungeonMonsterDead(s, req.MonsterIndex, req.MonsterId, cfg.NewTag, uint64(msg.PacketId), msg.EnsureIngressID())
	default:
		log.Game.Errorf("[%s]未处理的场景怪物掉落,请提交反馈修正", reflect.TypeOf(ty).Name())
	}
}

func (g *Game) Pickup(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PickupReq)
	rsp := &proto.PickupRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Items:  nil,
	}
	defer g.send(s, msg.PacketId, rsp)

	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return
	}

	if _, inside := scenePlayer.CurScene.(*model.SceneDungeon); inside {
		rsp.Items, rsp.Status = g.dungeonPickup(s, req.DropItemIndex, req.PickIndex)
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = g.worldPickup(s, scenePlayer, req.DropItemIndex, req.PickIndex)
	if changed != nil {
		g.notifyDungeonRewards(s, changed)
	}
}
