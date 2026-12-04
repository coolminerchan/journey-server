package logserver

import (
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/ofnet"
	"gucooing/lolo/protocol/proto"
)

func (g *LogServer) login(conn ofnet.Conn, msg *alg.GameMsg) bool {
	switch req := msg.Body.(type) {
	case *proto.ClientLogAuthReq:
		if req.LogServerToken != "114514" {
			return false
		}
		rsp := &proto.ClientLogAuthRsp{
			Status: proto.StatusCode_StatusCode_Ok,
		}
		conn.Send(msg.PacketId, rsp)
		return true
	default:
		// 异常消息
		return false
	}
}
