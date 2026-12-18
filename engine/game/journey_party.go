package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

// The offline client owns local combat simulation. These are presence flags
// for the explorers in the active scene only. They cannot reward, resolve or
// restart a dungeon, and never enter the persistent player record.
func (g *Game) androidPartyState(s *model.Player, id uint32, down bool) proto.StatusCode {
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.Player != s || sp.CurScene == nil {
		return proto.StatusCode_StatusCode_PlayerNotInChannel
	}
	view := sp.CurScene.GetScenePlayerInfo()
	if view == nil || view.Player != s || view.Team == nil || id == 0 || s.Character == nil || s.Character.CharacterMap[id] == nil {
		return proto.StatusCode_StatusCode_BadReq
	}
	team := view.Team
	if id != team.Char1 && id != team.Char2 && id != team.Char3 {
		return proto.StatusCode_StatusCode_BadReq
	}
	changed := view.UpdateJourneyDown(id, down)
	if _, inside := sp.CurScene.(*model.SceneDungeon); changed && !inside && sp.channelInfo != nil {
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateCharacterDead, id)
	}
	return proto.StatusCode_StatusCode_Ok
}

func (g *Game) JourneyCharacterDead(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.CharacterDeadRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	rsp.Status = g.androidPartyState(s, msg.Body.(*proto.CharacterDeadReq).CharacterId, true)
	g.mpActionReply(s, msg, rsp)
}
func (g *Game) JourneyCharacterRevive(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.CharacterReviveRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	rsp.Status = g.androidPartyState(s, msg.Body.(*proto.CharacterReviveReq).CharacterId, false)
	g.mpActionReply(s, msg, rsp)
}
