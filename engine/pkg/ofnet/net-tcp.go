package ofnet

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golang/snappy"
	pb "google.golang.org/protobuf/proto"

	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/cmd"
	"gucooing/lolo/protocol/proto"
)

type tcpNet struct {
	*netBase
	listener  net.Listener
	closeOnce sync.Once
}

func newTcpNet(addr string, base *netBase) (*tcpNet, error) {
	x := &tcpNet{
		netBase: base,
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	x.listener = listener
	x.statsTag = listener.Addr().String()
	return x, nil
}

func (x *tcpNet) Accept() (Conn, error) {
	if x == nil {
		return nil, errors.New("tcpNet is nil")
	}
	c, err := x.listener.Accept()
	if err != nil {
		return nil, err
	}
	tconn := &tcpConn{

		net:      x,
		conn:     c,
		buf:      bufio.NewReader(c),
		outbound: make(chan []byte, 512),
	}
	x.onConnOpen()
	go tconn.writeLoop()

	return tconn, nil
}

func (x *tcpNet) Close() error {
	if x == nil {
		return nil
	}
	var err error
	x.closeOnce.Do(func() {
		x.StopStatsLoop()
		err = x.listener.Close()
	})
	return err
}

type tcpConn struct {
	writeMu     sync.Mutex
	outbound    chan []byte
	queuedBytes atomic.Int64
	closeSocket sync.Once
	net         *tcpNet
	conn        net.Conn
	buf         *bufio.Reader
	uid         atomic.Uint32
	seqId       atomic.Uint32
	serverTag   atomic.Pointer[string]
	closed      atomic.Bool
}

func (x *tcpConn) GetSeqId() uint32 {
	return x.seqId.Load()
}

func (x *tcpConn) Read() (*alg.GameMsg, error) {
	for {
		x.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		if x.closed.Load() {
			return nil, net.ErrClosed
		}
		// head
		headLenByte := make([]byte, alg.TcpHeadSize)
		_, err := io.ReadFull(x.buf, headLenByte)
		if err != nil {
			return nil, err
		}
		headLen := binary.BigEndian.Uint16(headLenByte)
		if headLen == 0 || headLen > 4096 {
			return nil, errors.New("invalid packet header size")
		}

		headByte := make([]byte, headLen)
		_, err = io.ReadFull(x.buf, headByte)
		if err != nil {
			return nil, err
		}
		head := new(proto.PacketHead)
		err = pb.Unmarshal(headByte, head)
		if err != nil {
			x.net.log.Errorf("Could not parse PacketHead proto Error:%s\n", err)
			return nil, err
		}

		// body
		if head.BodyLen > alg.PacketMaxLen {
			return nil, errors.New("packet body exceeds inbound limit")
		}
		bodyByte := make([]byte, head.BodyLen)
		_, err = io.ReadFull(x.buf, bodyByte)
		if err != nil {
			return nil, err
		}
		x.net.recordRecvBytes(alg.TcpHeadSize + int(headLen) + int(head.BodyLen))
		bodyByte, err = alg.DecodePacketBody(head.Flag, bodyByte, 4*alg.PacketMaxLen)
		if err != nil {
			return nil, err
		}
		protoObj := cmd.Get().GetProtoObjByCmdId(head.MsgId)
		if protoObj == nil {
			x.net.log.Errorf("protoObj by cmdId:%d\n", head.MsgId)
			continue
		}
		err = pb.Unmarshal(bodyByte, protoObj)
		if err != nil {
			x.net.log.Errorf("unmarshal proto data err: %v\n", err)
			return nil, err
		}
		x.net.logMag(ClientMsg,
			x.tag(),
			x.uid.Load(),
			head,
			protoObj)
		gameMsg := &alg.GameMsg{
			IngressID:  alg.NextGameIngressID(),
			PacketHead: head,
			Body:       protoObj,
		}
		x.net.recordRequest()

		return gameMsg, nil
	}
}

func (x *tcpConn) SendBin(packetId, cmdId uint32, bodyByte []byte) {
	x.sendFrame(packetId, cmdId, bodyByte, nil)
}

func (x *tcpConn) sendFrame(packetId, cmdId uint32, bodyByte []byte, msg pb.Message) {
	x.writeMu.Lock()
	defer x.writeMu.Unlock()
	if x.closed.Load() {
		return
	}
	head := &proto.PacketHead{
		MsgId:    cmdId,
		Flag:     0,
		BodyLen:  0,
		SeqId:    x.seqId.Add(1),
		PacketId: packetId,

		TotalPackCount: 0,
	}

	if len(bodyByte) > alg.SnappySize {
		bodyByte = snappy.Encode(nil, bodyByte)
		head.Flag = 1
	}
	if msg != nil {
		x.net.logMag(ServerMsg, x.tag(), x.uid.Load(), head, msg)
	}
	head.BodyLen = uint32(len(bodyByte))
	headBytes, err := pb.Marshal(head)
	if err != nil {
		x.net.log.Errorf("marshal proto data err: %v\n", err)
		return
	}
	bin := make([]byte, alg.TcpHeadSize+len(headBytes)+len(bodyByte))

	binary.BigEndian.PutUint16(bin[:alg.TcpHeadSize], uint16(len(headBytes)))
	// 头部数据
	copy(bin[alg.TcpHeadSize:], headBytes)
	// proto数据
	copy(bin[alg.TcpHeadSize+len(headBytes):], bodyByte)

	// Sequence assignment and enqueue share the same lock. A slow connection
	// cannot block a room tick or retain an unbounded number of encoded frames.
	if x.queuedBytes.Add(int64(len(bin))) <= 32<<20 {
		select {
		case x.outbound <- bin:
			return
		default:
		}
	}
	x.queuedBytes.Add(-int64(len(bin)))
	x.stopWritesLocked()
	x.shutdownSocket()
}

func (x *tcpConn) writeLoop() {
	defer x.shutdownSocket()
	for frame := range x.outbound {
		_ = x.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		n, err := x.conn.Write(frame)
		x.queuedBytes.Add(-int64(len(frame)))
		x.net.recordSendBytes(n)
		if err != nil || n != len(frame) {
			x.Close()
			return
		}
	}
}

func (x *tcpConn) shutdownSocket() {
	x.closeSocket.Do(func() { _ = x.conn.Close(); x.net.onConnClose() })
}

func (x *tcpConn) stopWritesLocked() {
	if x.closed.Swap(true) {
		return
	}
	// Wake a pending inbound read, while allowing already queued replies to drain.
	_ = x.conn.SetReadDeadline(time.Now())
	close(x.outbound)
}

func (x *tcpConn) Send(packetId uint32, protoObj pb.Message) {
	if x.closed.Load() {
		return
	}
	cmdId := cmd.Get().GetCmdIdByProtoObj(protoObj)
	body, err := pb.Marshal(protoObj)
	if err != nil {
		log.Gate.Errorf("marshal proto data err: %v", err)
		return
	}
	x.sendFrame(packetId, cmdId, body, protoObj)
}
func (x *tcpConn) SetUID(uid uint32)       { x.uid.Store(uid) }
func (x *tcpConn) SetServerTag(tag string) { x.serverTag.Store(&tag) }
func (x *tcpConn) tag() string {
	if tag := x.serverTag.Load(); tag != nil {
		return *tag
	}
	return ""
}
func (x *tcpConn) Close() {
	x.writeMu.Lock()
	x.stopWritesLocked()
	x.writeMu.Unlock()
}

func (x *tcpConn) LocalAddr() net.Addr {
	return x.conn.LocalAddr()
}

func (x *tcpConn) RemoteAddr() net.Addr {
	return x.conn.RemoteAddr()
}
