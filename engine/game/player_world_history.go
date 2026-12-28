package game

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) worldHistoryScene(s *model.Player) uint32 {
	p := g.getWordInfo().getScenePlayer(s)
	if p == nil || p.CurScene == nil {
		return 0
	}
	if _, ok := p.CurScene.(*model.ScenePlayerInfo); !ok {
		return 0
	}
	return p.CurScene.GetSceneId()
}
func (g *Game) ChallengeStateUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChallengeStateUpdateReq)
	rsp := &proto.ChallengeStateUpdateRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer func() { g.send(s, msg.PacketId, rsp) }()
	c := gdconf.GetPreservedWorld()
	if c == nil {
		return
	}
	r, ok := c.Challenges[req.ChallengeId]
	scene := g.worldHistoryScene(s)
	catalog := gdconf.GetMapEvents()
	if !ok || scene == 0 || (r.SceneID != scene && (catalog == nil || !catalog.CategoryIDs[scene][14][req.ChallengeId])) || req.UseTime > 86400000 || req.BattleState == 1 && req.UseTime == 0 {
		return
	}
	key := fmt.Sprintf("challenge/%d", req.ChallengeId)
	_, knownState := proto.BattleState_name[int32(req.BattleState)]
	if !knownState || req.BattleState != 0 && !s.WorldRunActive(key) {
		return
	}
	changed := map[uint32]bool{}
	_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		row := &proto.ChallengeData{ChallengeId: req.ChallengeId, State: req.BattleState}
		if req.BattleState == proto.BattleState_BattleState_Finish {
			old := p.WorldHistory().Challenges[req.ChallengeId]
			previous := old != nil && old.State == 1 && old.UseTime > 0
			if !previous {
				p.RecordActivityEvent(101, scene, 1)
				p.RecordActivityEvent(118, scene, 1)
			}
			p.RecordSceneCompletion(scene, 14, req.ChallengeId, previous)
			row.UseTime = req.UseTime
			p.MergeSelfChallenge(&proto.PlayerChallengeInfo{ChallengeId: req.ChallengeId, UseTime: req.UseTime})
		}
		p.MergeChallenge(row)
		rsp.ChallengeData = pb.Clone(p.WorldHistory().Challenges[req.ChallengeId]).(*proto.ChallengeData)
		rsp.ChallengeData.State = req.BattleState
		rsp.ChallengeData.UseTime = row.UseTime
		return refreshQuestFacts(p, scene, changed)
	})
	rsp.Status = status
	if status != 1 {
		rsp.ChallengeData = nil
		return
	}
	if !s.WorldTransition(key, req.BattleState) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		rsp.ChallengeData = nil
		return
	}
	g.questNotice(s, changed, notice)
}
func (g *Game) RiddleStateUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.RiddleStateUpdateReq)
	rsp := &proto.RiddleStateUpdateRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if msg.PacketId != 0 {
		if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
			if v, ok := cached.(*proto.RiddleStateUpdateRsp); ok {
				restoreReply(rsp, v)
			}
			return
		}
	}
	scene := g.worldHistoryScene(s)
	c := gdconf.GetPreservedWorld()
	if c == nil || scene == 0 {
		return
	}
	if _, ok := c.Riddles[req.RiddleId]; !ok {
		return
	}
	mapCatalog := gdconf.GetMapEvents()
	if mapCatalog == nil || !mapCatalog.RiddleScenes[req.RiddleId][scene] {
		return
	}
	if req.IsWin && req.BattleState != proto.BattleState_BattleState_Finish {
		return
	}
	key := fmt.Sprintf("riddle/%d/%d", scene, req.RiddleId)
	if req.BattleState != proto.BattleState_BattleState_Start && !s.WorldRunActive(key) {
		return
	}
	if _, ok := proto.BattleState_name[int32(req.BattleState)]; !ok {
		return
	}
	changed := map[uint32]bool{}
	_, notice, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		row := &proto.RiddleData{RiddleId: req.RiddleId, State: req.BattleState, IsWin: req.IsWin}
		if req.IsWin {
			old := p.WorldHistory().Riddles[req.RiddleId]
			rsp.DynamicTreasureBoxBaseInfo, rsp.Status = g.stageRiddleBox(p, scene, req.RiddleId, old != nil && old.IsWin)
			if rsp.Status != 1 {
				return nil, nil, rsp.Status
			}
		}
		if req.IsWin {
			old := p.WorldHistory().Riddles[req.RiddleId]
			previous := old != nil && old.IsWin
			if !previous {
				p.RecordActivityEvent(102, scene, 1)
			}
			p.RecordSceneCompletion(scene, 15, req.RiddleId, previous)
		}
		p.MergeRiddle(row)
		rsp.RiddleData = pb.Clone(p.WorldHistory().Riddles[req.RiddleId]).(*proto.RiddleData)
		rsp.RiddleData.State = req.BattleState
		rsp.RiddleData.IsWin = req.IsWin
		return refreshQuestFacts(p, scene, changed)
	})
	rsp.Status = status
	if status != 1 {
		rsp.RiddleData = nil
		rsp.DynamicTreasureBoxBaseInfo = nil
		return
	}
	if !s.WorldTransition(key, req.BattleState) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		rsp.RiddleData = nil
		rsp.DynamicTreasureBoxBaseInfo = nil
		return
	}
	g.questNotice(s, changed, notice)
	if msg.PacketId != 0 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	s.SetActiveTime()
}
