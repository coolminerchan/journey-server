package resumable

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const subprotocol = "overfield.resume.v1"
const defaultGrace = 4 * time.Minute
const frameData byte = 1
const frameAck byte = 2
const frameClose byte = 3

var errApplication = errors.New("game application connection ended")
var errEndRequested = errors.New("game client ended the session")

type hello struct {
	Version      int    `json:"version"`
	Session      string `json:"session,omitempty"`
	Received     uint64 `json:"received"`
	Error        string `json:"error,omitempty"`
	GraceSeconds int    `json:"grace_seconds,omitempty"`
}

func readHello(ctx context.Context, ws *websocket.Conn) (hello, error) {
	var result hello
	ws.SetReadLimit(2048)
	_, data, err := ws.Read(ctx)
	if err != nil {
		return result, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&result); err != nil {
		return result, errors.New("invalid transport hello")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return result, errors.New("invalid transport hello")
	}
	return result, nil
}

func writeHello(ctx context.Context, ws *websocket.Conn, value hello) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return ws.Write(ctx, websocket.MessageText, data)
}

// endpoint's received position advances only after data has been accepted by
// its stable application sink. The receive lock covers both the write and ACK
// position, including when an old link is being replaced.
type endpoint struct {
	out          *sendBuffer
	recvMu       sync.Mutex
	received     uint64
	sink         io.Writer
	afterReceive func() // deterministic network-fault injection in package tests
}

func (e *endpoint) position() uint64 { e.recvMu.Lock(); defer e.recvMu.Unlock(); return e.received }

func (e *endpoint) accept(position uint64, data []byte) (uint64, error) {
	e.recvMu.Lock()
	defer e.recvMu.Unlock()
	if len(data) == 0 || len(data) > chunkSize || position > e.received || position+uint64(len(data)) < position {
		return e.received, errOffset
	}
	end := position + uint64(len(data))
	if end <= e.received {
		return e.received, nil
	}
	data = data[e.received-position:]
	for len(data) > 0 {
		n, err := e.sink.Write(data)
		if n > 0 {
			e.received += uint64(n)
			data = data[n:]
		}
		if err != nil {
			return e.received, err
		}
		if n == 0 {
			return e.received, io.ErrShortWrite
		}
	}
	if e.afterReceive != nil {
		e.afterReceive()
	}
	return e.received, nil
}

type link struct {
	ws *websocket.Conn
	mu sync.Mutex
}

func (l *link) write(ctx context.Context, kind byte, position uint64, data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	message := make([]byte, 9+len(data))
	message[0] = kind
	binary.BigEndian.PutUint64(message[1:9], position)
	copy(message[9:], data)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return l.ws.Write(ctx, websocket.MessageBinary, message)
}

func runLink(ctx context.Context, ws *websocket.Conn, e *endpoint, peerReceived uint64) error {
	if err := e.out.ack(peerReceived); err != nil {
		return err
	}
	ws.SetReadLimit(chunkSize + 9)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l := &link{ws: ws}
	sendDone := make(chan error, 1)
	go func() {
		position := peerReceived
		for {
			data, err := e.out.next(ctx, position)
			if err == nil {
				err = l.write(ctx, frameData, data.offset, data.data)
			}
			if err != nil {
				sendDone <- err
				ws.CloseNow()
				return
			}
			position += uint64(len(data.data))
		}
	}()
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ping, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := ws.Ping(ping)
				cancel()
				if err != nil {
					ws.CloseNow()
					return
				}
			}
		}
	}()
	var readErr error
	for {
		kind, message, err := ws.Read(ctx)
		if err != nil {
			readErr = err
			break
		}
		if kind != websocket.MessageBinary || len(message) < 9 {
			readErr = errOffset
			break
		}
		position := binary.BigEndian.Uint64(message[1:9])
		switch message[0] {
		case frameAck:
			if len(message) != 9 {
				err = errOffset
			} else {
				err = e.out.ack(position)
			}
		case frameData:
			var received uint64
			received, err = e.accept(position, message[9:])
			if err != nil && !errors.Is(err, errOffset) {
				err = fmt.Errorf("%w: %v", errApplication, err)
			}
			if err == nil {
				err = l.write(ctx, frameAck, received, nil)
			}
		case frameClose:
			if len(message) != 9 || position != 0 {
				err = errOffset
			} else {
				err = errEndRequested
			}
		default:
			err = errOffset
		}
		if err != nil {
			readErr = err
			break
		}
	}
	cancel()
	ws.CloseNow()
	<-sendDone
	<-pingDone
	return readErr
}

func endLink(ws *websocket.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	message := make([]byte, 9)
	message[0] = frameClose
	_ = ws.Write(ctx, websocket.MessageBinary, message)
}
