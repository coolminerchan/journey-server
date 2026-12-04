package game

import (
	"encoding/json"
	"errors"
	pb "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/cmd"
	"gucooing/lolo/protocol/proto"
	"maps"
	"math/rand/v2"
	"slices"
	"time"
)

const chessWidth = 13
const chessFurniture = 5044010

type chessTable struct {
	Phase       int32
	Players     [2]uint32
	Watching    map[uint32]bool
	Cells       [chessWidth * chessWidth]int32
	First, Turn uint32
	Deadline    int64
}

func (b *chessTable) seated(id uint32) bool {
	return id != 0 && (b.Players[0] == id || b.Players[1] == id)
}
func (b *chessTable) opponent(id uint32) uint32 {
	if b.Players[0] == id {
		return b.Players[1]
	}
	return b.Players[0]
}
func chessWin(board []int32, row, col int32) bool {
	if row < 0 || col < 0 || row >= chessWidth || col >= chessWidth || len(board) != chessWidth*chessWidth {
		return false
	}
	color := board[row*chessWidth+col]
	if color == 0 {
		return false
	}
	for _, d := range [][2]int32{{0, 1}, {1, 0}, {1, 1}, {1, -1}} {
		length := 1
		for _, sign := range []int32{-1, 1} {
			dy, dx := d[0]*sign, d[1]*sign
			for y, x := row+dy, col+dx; y >= 0 && x >= 0 && y < chessWidth && x < chessWidth && board[y*chessWidth+x] == color; y, x = y+dy, x+dx {
				length++
			}
		}
		if length >= 5 {
			return true
		}
	}
	return false
}
func (c *ChannelInfo) saveChess(id int64, b *chessTable) error {
	raw, e := json.Marshal(b)
	if e != nil {
		return e
	}
	if e = db.SaveGomokuTable(c.ChannelId, id, raw); e != nil {
		return e
	}
	if c.chessTables == nil {
		c.chessTables = map[int64]*chessTable{}
	}
	c.chessTables[id] = b
	return nil
}
func (c *ChannelInfo) loadChess(id int64) (*chessTable, error) {
	if c.chessTables == nil {
		c.chessTables = map[int64]*chessTable{}
	}
	if b := c.chessTables[id]; b != nil {
		return b, nil
	}
	b := &chessTable{Watching: map[uint32]bool{}}
	raw, e := db.GomokuTable(c.ChannelId, id)
	if e != nil {
		return nil, e
	}
	if len(raw) > 0 {
		if e = json.Unmarshal(raw, b); e != nil {
			return nil, e
		}
		if b.Phase < 0 || b.Phase > 3 {
			return nil, errors.New("invalid chess checkpoint")
		}
		// A room reopened after a restart has no returning seat leases.
		b.Players = [2]uint32{}
		b.Watching = map[uint32]bool{}
		b.Turn = 0
		b.Deadline = 0
		if b.Phase == 1 || b.Phase == 2 {
			b.Phase = 3
		}
	}
	c.chessTables[id] = b
	return b, nil
}
func (b *chessTable) copy() *chessTable { v := *b; v.Watching = maps.Clone(b.Watching); return &v }
func (c *ChannelInfo) chessNotify(b *chessTable, m pb.Message) {
	for id, p := range c.allPlayer {
		if (b.seated(id) || b.Watching[id]) && p.Conn != nil {
			p.Conn.Send(0, m)
		}
	}
}
func (c *ChannelInfo) chessOver(id int64, b *chessTable, winner uint32, reason int32) {
	c.chessNotify(b, &proto.GomokuOnlinePlayerRemoveNotice{Status: 1, Id: id, WinnerId: int64(winner), OverReason: reason})
	for _, idPlayer := range b.Players {
		if p := c.allPlayer[idPlayer]; p != nil && p.Conn != nil {
			p.Conn.Send(0, &proto.GomokuOnlineSettlementNotice{Status: 1, Id: id, IsWin: idPlayer == winner, OverReason: reason})
		}
	}
}
func (c *ChannelInfo) tickChess(now time.Time) {
	for id, old := range c.chessTables {
		if old.Phase != 2 || old.Deadline > now.UnixMilli() {
			continue
		}
		b := old.copy()
		b.Phase = 3
		b.Turn = 0
		b.Deadline = 0
		if e := c.saveChess(id, b); e != nil {
			log.Game.Errorf("save expired chess table: %v", e)
			continue
		}
		c.chessOver(id, b, old.opponent(old.Turn), 4)
	}
}
func (c *ChannelInfo) removeChess(id int64) {
	b := c.chessTables[id]
	if b == nil {
		return
	}
	if e := db.SaveGomokuTable(c.ChannelId, id, nil); e != nil {
		log.Game.Errorf("remove chess table: %v", e)
		return
	}
	if b.Phase != 3 {
		c.chessOver(id, b, 0, 3)
	}
	delete(c.chessTables, id)
}
func (c *ChannelInfo) leaveChess(player uint32) {
	for id, b := range c.chessTables {
		if b.seated(player) || b.Watching[player] {
			if e := c.chessLeave(id, player, b); e != nil {
				log.Game.Errorf("leave chess table: %v", e)
			}
		}
	}
}
func (c *ChannelInfo) chessLeave(id int64, player uint32, old *chessTable) error {
	b := old.copy()
	seated := b.seated(player)
	if seated {
		if b.Players[0] == player {
			b.Players[0] = 0
		} else {
			b.Players[1] = 0
		}
		if b.Phase == 2 {
			b.Phase = 3
		} else if b.Phase != 3 {
			b.Phase = 0
		}
		b.First = 0
		b.Turn = 0
		b.Deadline = 0
	} else {
		delete(b.Watching, player)
	}
	if err := c.saveChess(id, b); err != nil {
		return err
	}
	c.chessNotify(old, &proto.GomokuOnlinePlayerLeaveNotice{Status: 1, Id: id, PlayerId: player, IsPlayer: seated})
	if seated && old.Phase == 2 {
		c.chessOver(id, old, old.opponent(player), 2)
	}
	return nil
}
func (g *Game) GomokuOnline(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(interface{ GetId() int64 })
	id := req.GetId()
	requestCode := cmd.Get().GetCmdIdByProtoObj(msg.Body.(pb.Message))
	out := cmd.Get().GetProtoObjByCmdId(requestCode + 1)
	status := proto.StatusCode_StatusCode_BadReq
	request := msg.Body.(pb.Message)
	mutation := requestCode != cmd.GetGomokuOnlineChessboardReq
	if mutation {
		if cached, seen := s.LifeActionReplay(msg.PacketId, request); seen {
			if cached != nil {
				g.send(s, msg.PacketId, cached)
			} else {
				m := out.ProtoReflect()
				m.Set(m.Descriptor().Fields().ByNumber(1), protoreflect.ValueOfEnum(protoreflect.EnumNumber(status)))
				g.send(s, msg.PacketId, out)
			}
			return
		}
	}
	defer func() {
		m := out.ProtoReflect()
		f := m.Descriptor().Fields().ByNumber(1)
		m.Set(f, protoreflect.ValueOfEnum(protoreflect.EnumNumber(status)))
		if mutation && status == 1 {
			s.RememberLifeAction(msg.PacketId, request, out)
		}
		g.send(s, msg.PacketId, out)
	}()
	if !gdconf.GetGameplayRules().GomokuOnlineEnabled {
		status = proto.StatusCode_StatusCode_ModuleClose
		return
	}
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.channelInfo == nil {
		return
	}
	c := sp.channelInfo
	if id <= 0 || c.channelType != model.ChannelTypePrivate || c.sceneGardenData == nil || c.sceneGardenData.SceneId != 9999 || c.sceneGardenData.ReadOnly {
		return
	}
	f := c.sceneGardenData.GardenFurnitureInfoMap[id]
	if f == nil || f.FurnitureItemId != chessFurniture {
		return
	}
	now := time.Now()
	c.tickChess(now)
	old, err := c.loadChess(id)
	if err != nil {
		status = proto.StatusCode_StatusCode_SysErr
		return
	}
	b := old.copy()
	pid := s.UserId
	limit := int64(model.GiftGlobalLimit("Gomoku_OnLine_FailTime", 60)) * 1000
	var notify pb.Message
	var ended bool
	var winner uint32
	switch q := msg.Body.(type) {
	case *proto.GetGomokuOnlineChessboardReq:
		rsp := out.(*proto.GetGomokuOnlineChessboardRsp)
		rsp.BoardState = b.Phase
		rsp.Board = slices.Clone(b.Cells[:])
		rsp.NextPlayerId = b.Turn
		rsp.TurnDeadline = b.Deadline
		for _, p := range b.Players {
			if basic, ok := db.GetGameBasic(p); ok {
				rsp.ChestPlayers = append(rsp.ChestPlayers, g.PlayerBriefInfo(basic))
			}
		}
		for _, p := range slices.Sorted(maps.Keys(b.Watching)) {
			if basic, ok := db.GetGameBasic(p); ok {
				rsp.WatchPlayers = append(rsp.WatchPlayers, g.PlayerBriefInfo(basic))
			}
		}
		status = 1
		return
	case *proto.GomokuOnlinePlayerLeaveReq:
		if !b.seated(pid) && !b.Watching[pid] {
			return
		}
		if err = c.chessLeave(id, pid, old); err != nil {
			status = proto.StatusCode_StatusCode_SysErr
		} else {
			status = 1
		}
		return
	case *proto.GomokuOnlinePlayerWatchReq, *proto.GomokuOnlinePlayerReadyReq:
		for other, table := range c.chessTables {
			if other != id && (table.seated(pid) || table.Watching[pid]) {
				return
			}
		}
		if ready, ok := q.(*proto.GomokuOnlinePlayerReadyReq); ok {
			if ready.CoinNum != 0 || b.Watching[pid] {
				return
			}
			if b.Phase == 3 {
				b = &chessTable{Watching: maps.Clone(b.Watching)}
			}
			if b.seated(pid) {
				status = 1
				return
			}
			if b.Players[0] == 0 {
				b.Players[0] = pid
			} else if b.Players[1] == 0 {
				b.Players[1] = pid
			} else {
				return
			}
			if b.Players[0] != 0 && b.Players[1] != 0 {
				b.Phase = 1
				b.First = b.Players[rand.IntN(2)]
			}
			notify = &proto.GomokuOnlinePlayerNotice{Status: 1, FirstPlayerId: int64(b.First), Player1Id: int64(b.Players[0]), Player2Id: int64(b.Players[1])}
		} else {
			if b.seated(pid) {
				return
			}
			if b.Watching[pid] {
				status = 1
				return
			}
			b.Watching[pid] = true
			notify = &proto.GomokuOnlinePlayerWatchNotice{Status: 1, Id: id, PlayerId: pid}
		}
	case *proto.GomokuOnlinePlayerStartPlayReq:
		if !b.seated(pid) {
			return
		}
		if b.Phase != 1 && b.Phase != 2 {
			return
		}
		if b.Phase == 1 {
			b.Phase = 2
			b.Turn = b.First
			b.Deadline = now.UnixMilli() + limit
			notify = &proto.GomokuOnlinePlayerStartPlayNotice{Status: 1, Id: id, FirstPlayerId: b.First, TurnDeadline: b.Deadline}
		}
		out.(*proto.GomokuOnlinePlayerStartPlayRsp).TurnDeadline = b.Deadline
	case *proto.GomokuOnlinePlayerPlaceStoneReq:
		if b.Phase != 2 || b.Turn != pid || q.Row < 0 || q.Col < 0 || q.Row >= chessWidth || q.Col >= chessWidth {
			return
		}
		n := q.Row*chessWidth + q.Col
		if b.Cells[n] != 0 {
			return
		}
		stone := int32(2)
		if pid == b.First {
			stone = 1
		}
		b.Cells[n] = stone
		won := chessWin(b.Cells[:], q.Row, q.Col)
		ended = won || !slices.Contains(b.Cells[:], 0)
		if ended {
			b.Phase = 3
			b.Turn = 0
			b.Deadline = 0
			if won {
				winner = pid
			}
		} else {
			b.Turn = b.opponent(pid)
			b.Deadline = now.UnixMilli() + limit
		}
		rsp := out.(*proto.GomokuOnlinePlayerPlaceStoneRsp)
		rsp.IsWin = won
		rsp.NextPlayerId = b.Turn
		rsp.TurnDeadline = b.Deadline
		notify = &proto.GomokuOnlinePlayerPlaceStoneNotice{Status: 1, Id: id, Row: q.Row, Col: q.Col, Chess: stone, NextPlayerId: b.Turn, TurnDeadline: b.Deadline, IsWin: won}
	default:
		return
	}
	if err = c.saveChess(id, b); err != nil {
		pb.Reset(out)
		status = proto.StatusCode_StatusCode_SysErr
		return
	}
	status = 1
	if notify != nil {
		c.chessNotify(b, notify)
	}
	if ended {
		reason := int32(0)
		if winner != 0 {
			reason = 1
		}
		c.chessOver(id, b, winner, reason)
	}
}
