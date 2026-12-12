package resumable

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type ServerOptions struct {
	Gateway     string
	Verify      func(uid, token string) bool
	GameTicket  func(uid string) (string, error)
	Grace       time.Duration
	BufferBytes int
	MaxSessions int
}

type Server struct {
	ctx      context.Context
	cancel   context.CancelFunc
	options  ServerOptions
	mu       sync.Mutex
	sessions map[string]*serverSession
	rejected uint64
	closed   bool
}

type serverSession struct {
	manager    *Server
	id, uid    string
	ctx        context.Context
	cancel     context.CancelFunc
	e          *endpoint
	attach     sync.Mutex
	mu         sync.Mutex
	ws         *websocket.Conn
	inner      net.Conn
	timer      *time.Timer
	generation uint64
	closed     bool
	once       sync.Once
}

func NewServer(ctx context.Context, options ServerOptions) (*Server, error) {
	addr, err := netip.ParseAddrPort(options.Gateway)
	if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 || options.Verify == nil || options.GameTicket == nil {
		return nil, errors.New("resumable gateway requires a fixed loopback game address and identity verifier")
	}
	if options.Grace <= 0 {
		options.Grace = defaultGrace
	}
	if options.BufferBytes <= 0 {
		options.BufferBytes = defaultBuffer
	}
	if options.MaxSessions <= 0 {
		options.MaxSessions = 64
	}
	ctx, cancel := context.WithCancel(ctx)
	return &Server{ctx: ctx, cancel: cancel, options: options, sessions: make(map[string]*serverSession)}, nil
}

func (m *Server) create(uid string) (*serverSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || len(m.sessions) >= m.options.MaxSessions {
		m.rejected++
		return nil, errors.New("session limit")
	}
	id, err := newSecret()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(m.ctx)
	s := &serverSession{manager: m, id: id, uid: uid, ctx: ctx, cancel: cancel}
	s.e = &endpoint{out: newBuffer(m.options.BufferBytes)}
	s.e.sink = &firstVerifyWriter{uid: uid, open: s.openGame}
	m.sessions[id] = s
	return s, nil
}

func (s *serverSession) openGame(first []byte) (io.Writer, error) {
	token, err := s.manager.options.GameTicket(s.uid)
	if err != nil {
		return nil, errors.New("game identity unavailable")
	}
	first, err = replaceVerifyToken(first, s.uid, token)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 8 * time.Second}
	conn, err := dialer.DialContext(s.ctx, "tcp", s.manager.options.Gateway)
	if err != nil {
		return nil, errors.New("game backend unavailable")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		conn.Close()
		return nil, errClosed
	}
	s.inner = conn
	s.mu.Unlock()
	conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if err = writeAll(conn, first); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetWriteDeadline(time.Time{})
	go s.readGame(conn)
	return conn, nil
}

func (s *serverSession) readGame(conn net.Conn) {
	defer s.close()
	buffer := make([]byte, chunkSize)
	for {
		n, err := conn.Read(buffer)
		if n > 0 {
			if e := s.e.out.append(s.ctx, buffer[:n]); e != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *serverSession) close() {
	s.once.Do(func() {
		s.cancel()
		s.e.out.close()
		s.mu.Lock()
		s.closed = true
		if s.timer != nil {
			s.timer.Stop()
		}
		if s.ws != nil {
			s.ws.CloseNow()
		}
		if s.inner != nil {
			s.inner.Close()
		}
		s.mu.Unlock()
		m := s.manager
		m.mu.Lock()
		delete(m.sessions, s.id)
		m.mu.Unlock()
	})
}

func (s *serverSession) detach(ws *websocket.Conn, generation uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ws != ws || s.generation != generation {
		return
	}
	s.ws = nil
	s.timer = time.AfterFunc(s.manager.options.Grace, func() {
		s.attach.Lock()
		defer s.attach.Unlock()
		s.mu.Lock()
		expired := !s.closed && s.ws == nil && s.generation == generation
		s.mu.Unlock()
		if expired {
			s.close()
		}
	})
}

func (m *Server) Close() {
	m.cancel()
	m.mu.Lock()
	m.closed = true
	all := make([]*serverSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	for _, s := range all {
		s.close()
	}
}

func (m *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet || r.Header.Get("Origin") != "" {
		http.Error(w, "native game transport required", http.StatusForbidden)
		return
	}
	auths, uids := r.Header.Values("Authorization"), r.Header.Values("X-Game-UID")
	if len(auths) != 1 || len(uids) != 1 || !uidValid(uids[0]) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	scheme, token, ok := strings.Cut(auths[0], " ")
	if !ok || scheme != "Bearer" || !secretValid(token) || !m.options.Verify(uids[0], token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{subprotocol}})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	if ws.Subprotocol() != subprotocol {
		return
	}
	handshake, cancel := context.WithTimeout(m.ctx, 10*time.Second)
	defer cancel()
	h, err := readHello(handshake, ws)
	if err != nil {
		return
	}
	fail := func(reason string) { _ = writeHello(handshake, ws, hello{Version: 1, Error: reason}) }
	if h.Version != 1 || h.Error != "" || h.GraceSeconds != 0 {
		fail("invalid_hello")
		return
	}
	var s *serverSession
	if h.Session == "" {
		if h.Received != 0 {
			fail("invalid_position")
			return
		}
		s, err = m.create(uids[0])
		if err != nil {
			fail("session_limit")
			return
		}
	} else {
		if !secretValid(h.Session) {
			fail("session_expired")
			return
		}
		m.mu.Lock()
		s = m.sessions[h.Session]
		m.mu.Unlock()
		if s == nil || s.uid != uids[0] {
			fail("session_expired")
			return
		}
	}
	s.attach.Lock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.attach.Unlock()
		fail("session_expired")
		return
	}
	if s.ws != nil {
		s.ws.CloseNow()
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	s.ws = ws
	s.generation++
	generation := s.generation
	s.mu.Unlock()
	if err = s.e.out.ack(h.Received); err != nil {
		s.attach.Unlock()
		s.detach(ws, generation)
		fail("invalid_position")
		return
	}
	reply := hello{Version: 1, Session: s.id, Received: s.e.position(), GraceSeconds: max(1, int(m.options.Grace/time.Second))}
	err = writeHello(handshake, ws, reply)
	s.attach.Unlock()
	if err == nil {
		err = runLink(s.ctx, ws, s.e, h.Received)
		if errors.Is(err, errOffset) || errors.Is(err, errApplication) || errors.Is(err, errEndRequested) {
			s.mu.Lock()
			current := s.ws == ws && s.generation == generation
			s.mu.Unlock()
			if current {
				s.close()
			}
		}
	}
	s.detach(ws, generation)
}

// Snapshot copies pointers first. Never hold the registry lock while inspecting a stream.
func (m *Server) Snapshot() (active, waiting, capacity int, rejected uint64) {
	m.mu.Lock()
	all := make([]*serverSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	rejected = m.rejected
	m.mu.Unlock()
	for _, s := range all {
		s.mu.Lock()
		if !s.closed {
			if s.ws != nil {
				active++
			} else {
				waiting++
			}
		}
		s.mu.Unlock()
	}
	return active, waiting, m.options.MaxSessions, rejected
}
