package resumable

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type Credential struct {
	UID, Token string
	ExpiresAt  time.Time
}

var ErrAuthorization = errors.New("transport authorization rejected")

type ClientOptions struct {
	Endpoint, UID, Bootstrap string
	HTTPClient               *http.Client
	Issue                    func(context.Context) (Credential, error)
	State                    func(string)
	Grace                    time.Duration
	BufferBytes              int
	RetryDelay               time.Duration
}

type Client struct {
	ctx         context.Context
	cancel      context.CancelFunc
	options     ClientOptions
	listener    net.Listener
	mu          sync.Mutex
	connections map[net.Conn]bool
	active      bool
	closed      bool
	fatal       chan error
	wg          sync.WaitGroup
	stateMu     sync.Mutex
	lastState   string
	currentWS   *websocket.Conn
}

func ListenClient(ctx context.Context, options ClientOptions) (*Client, error) {
	u, err := url.Parse(options.Endpoint)
	if err != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid game transport endpoint")
	}
	switch u.Scheme {
	case "https", "wss":
	case "http", "ws":
		ip, err := netip.ParseAddr(u.Hostname())
		if err != nil || !ip.IsLoopback() {
			return nil, errors.New("game transport requires HTTPS outside loopback")
		}
	default:
		return nil, errors.New("game transport requires HTTPS")
	}
	if !uidValid(options.UID) || !secretValid(options.Bootstrap) || options.Issue == nil {
		return nil, errors.New("invalid game launch identity")
	}
	if options.Grace <= 0 {
		options.Grace = defaultGrace
	}
	if options.RetryDelay <= 0 {
		options.RetryDelay = time.Second
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &Client{ctx: ctx, cancel: cancel, options: options, listener: listener, connections: make(map[net.Conn]bool), fatal: make(chan error, 1)}
	c.wg.Add(1)
	go c.acceptLoop()
	c.emit("connecting")
	return c, nil
}

func (c *Client) Address() string     { return c.listener.Addr().String() }
func (c *Client) Fatal() <-chan error { return c.fatal }

func (c *Client) emit(state string) {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if c.lastState != state {
		c.lastState = state
		if c.options.State != nil {
			c.options.State(state)
		}
	}
}

func (c *Client) fail(message string) {
	if c.ctx.Err() != nil {
		return
	}
	c.emit("expired")
	select {
	case c.fatal <- errors.New(message):
	default:
	}
}

func (c *Client) acceptLoop() {
	defer c.wg.Done()
	for {
		conn, err := c.listener.Accept()
		if err != nil {
			return
		}
		c.mu.Lock()
		if c.closed || len(c.connections) >= 4 {
			c.mu.Unlock()
			conn.Close()
			continue
		}
		c.connections[conn] = true
		c.wg.Add(1)
		c.mu.Unlock()
		go func() {
			defer c.wg.Done()
			defer conn.Close()
			defer func() { c.mu.Lock(); delete(c.connections, conn); c.mu.Unlock() }()
			c.serve(conn)
		}()
	}
}

type deadlineWriter struct{ net.Conn }

func (w deadlineWriter) Write(p []byte) (int, error) {
	w.SetWriteDeadline(time.Now().Add(10 * time.Second))
	n, err := w.Conn.Write(p)
	w.SetWriteDeadline(time.Time{})
	return n, err
}

func (c *Client) serve(conn net.Conn) {
	conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	first, err := readVerify(conn, c.options.UID, c.options.Bootstrap)
	if err != nil {
		return
	}
	conn.SetReadDeadline(time.Time{})
	c.mu.Lock()
	if c.active || c.closed {
		c.mu.Unlock()
		return
	}
	c.active = true
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.active = false; c.mu.Unlock() }()
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	e := &endpoint{out: newBuffer(c.options.BufferBytes), sink: deadlineWriter{conn}}
	defer e.out.close()
	if err = e.out.append(ctx, first); err != nil {
		return
	}
	appDone := make(chan struct{})
	go func() {
		defer close(appDone)
		defer func() {
			c.mu.Lock()
			ws := c.currentWS
			c.mu.Unlock()
			if ws != nil && ctx.Err() == nil {
				endLink(ws)
			}
			cancel()
		}()
		buffer := make([]byte, chunkSize)
		for {
			n, err := conn.Read(buffer)
			if n > 0 {
				if e.out.append(ctx, buffer[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() { cancel(); conn.Close(); <-appDone }()
	var sessionID string
	missingSince := time.Now()
	for ctx.Err() == nil {
		c.mu.Lock()
		closing := c.closed
		c.mu.Unlock()
		if closing {
			return
		}
		if time.Since(missingSince) >= c.options.Grace {
			c.fail("连接恢复已超时，请重新进入游戏")
			return
		}
		handshake, stop := context.WithTimeout(ctx, 15*time.Second)
		credential, err := c.options.Issue(handshake)
		var ws *websocket.Conn
		var reply hello
		permanent := false
		if errors.Is(err, ErrAuthorization) {
			permanent = true
		}
		if err == nil {
			if credential.UID != c.options.UID || !secretValid(credential.Token) || !credential.ExpiresAt.After(time.Now()) {
				permanent = true
				err = errors.New("wrong transport identity")
			}
		}
		if err == nil {
			headers := http.Header{"Authorization": []string{"Bearer " + credential.Token}, "X-Game-UID": []string{credential.UID}}
			var response *http.Response
			ws, response, err = websocket.Dial(handshake, c.options.Endpoint, &websocket.DialOptions{HTTPClient: c.options.HTTPClient, HTTPHeader: headers, Subprotocols: []string{subprotocol}})
			if response != nil && (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusNotFound) {
				permanent = true
			}
		}
		if err == nil {
			if ws.Subprotocol() != subprotocol {
				permanent = true
				err = errors.New("unsupported transport")
			}
		}
		if err == nil {
			err = writeHello(handshake, ws, hello{Version: 1, Session: sessionID, Received: e.position()})
		}
		if err == nil {
			reply, err = readHello(handshake, ws)
		}
		if err == nil {
			if reply.Version != 1 || reply.Error != "" || !secretValid(reply.Session) || (sessionID != "" && reply.Session != sessionID) {
				permanent = reply.Error != "session_limit"
				err = errors.New("game session unavailable")
			}
		}
		stop()
		if err != nil {
			if ws != nil {
				ws.CloseNow()
			}
			if permanent {
				c.fail("游戏连接会话已失效或服务端不支持恢复，请重新进入")
				return
			}
			c.emit("reconnecting")
			select {
			case <-ctx.Done():
				return
			case <-time.After(c.options.RetryDelay):
				continue
			}
		}
		sessionID = reply.Session
		if err = e.out.ack(reply.Received); err != nil {
			ws.CloseNow()
			c.fail("游戏连接状态不一致，请重新进入")
			return
		}
		c.emit("connected")
		c.mu.Lock()
		c.currentWS = ws
		c.mu.Unlock()
		err = runLink(ctx, ws, e, reply.Received)
		c.mu.Lock()
		if c.currentWS == ws {
			c.currentWS = nil
		}
		c.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errOffset) || errors.Is(err, errApplication) {
			c.fail("游戏连接状态异常，请重新进入")
			return
		}
		missingSince = time.Now()
		c.emit("reconnecting")
	}
}

func (c *Client) Close() {
	c.mu.Lock()
	c.closed = true
	ws := c.currentWS
	c.mu.Unlock()
	if ws != nil {
		endLink(ws)
	}
	c.cancel()
	c.mu.Lock()
	c.listener.Close()
	for conn := range c.connections {
		conn.Close()
	}
	c.mu.Unlock()
	c.wg.Wait()
}
