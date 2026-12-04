package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) Tutorial(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TutorialReq)
	rsp := &proto.TutorialRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	if req.TutorialId == 9 {
		if scene := g.worldHistoryScene(s); scene != 100 && !(scene == 9999 && s.PrologueRewarded) {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			return
		}
		_, rsp.Status = g.grantPrologue(s)
	}
}
