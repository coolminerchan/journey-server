package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) mpReplay(s *model.Player, msg *alg.GameMsg, rejected pb.Message) bool {
	old, replay := s.LifeActionReplay(msg.PacketId, msg.Body)
	if replay {
		if old == nil {
			old = rejected
		}
		g.send(s, msg.PacketId, old)
	}
	return replay
}
func (g *Game) mpActionReply(s *model.Player, msg *alg.GameMsg, rsp pb.Message) {
	if v, ok := rsp.(interface{ GetStatus() proto.StatusCode }); ok && v.GetStatus() == 1 {
		s.RememberLifeAction(msg.PacketId, msg.Body, rsp)
	}
	g.send(s, msg.PacketId, rsp)
}
