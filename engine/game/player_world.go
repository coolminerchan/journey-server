package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) WorldLevelAchieveList(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.WorldLevelAchieveListRsp{
		Status:            proto.StatusCode_StatusCode_Ok,
		Achieves:          s.WorldLevelAchievements(),
		UnlockWorldLevels: s.KnownWorldLevelUnlocks(),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) UnlockWorldLevel(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.UnlockWorldLevelReq)
	status := s.UnlockWorldLevel(req.WorldLevel)
	if status == proto.StatusCode_StatusCode_Ok {
		s.SavePlayer()
	}
	g.send(s, msg.PacketId, &proto.UnlockWorldLevelRsp{Status: status, WorldLevel: req.WorldLevel})
}

func (g *Game) ChangeWorldLevel(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeWorldLevelReq)
	status := s.ChangeWorldLevel(req.WorldLevel)
	if status == proto.StatusCode_StatusCode_Ok {
		s.SavePlayer()
	}
	g.send(s, msg.PacketId, &proto.ChangeWorldLevelRsp{Status: status, WorldLevel: s.GetSceneModel().WorldLevel})
}
