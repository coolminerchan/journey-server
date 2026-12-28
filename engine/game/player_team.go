package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) UpdateTeam(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.UpdateTeamReq)
	rsp := &proto.UpdateTeamRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(
			s, proto.SceneActionType_SceneActionType_UpdateTeam, req.Char1)
	}()

	// 更新队伍
	upChar := func(target *uint32, char uint32) bool {
		*target = char
		return true
	}
	teamInfo := s.GetTeamModel().GetTeamInfo()
	previousCaptain := teamInfo.Char1
	upChar(&teamInfo.Char1, req.Char1)
	upChar(&teamInfo.Char2, req.Char2)
	upChar(&teamInfo.Char3, req.Char3)
	if previousCaptain != 0 && previousCaptain != teamInfo.Char1 && teamInfo.Char1 != 0 && s.Character != nil && s.Character.CharacterMap[teamInfo.Char1] != nil {
		s.RecordActivityEvent(128, teamInfo.Char1, 1)
	}
	// Refresh the public scene's view even when a saved snapshot replaced TeamInfo.
	if sp := g.getWordInfo().getScenePlayer(s); sp != nil {
		if world, ok := sp.CurScene.(*model.ScenePlayerInfo); ok {
			world.SetTeam(*teamInfo)
		}
	}
	// 更新基础信息
	if err := s.UpBasicByTeam(); err != nil {
		log.Game.Errorf("UserId:%v UpBasicByTeam err:%s", s.UserId, err.Error())
	}
}
