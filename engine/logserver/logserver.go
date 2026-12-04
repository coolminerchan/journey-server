package logserver

import (
	"errors"
	"io"

	"github.com/gin-gonic/gin"

	"gucooing/lolo/config"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/pkg/ofnet"
)

type LogServer struct {
	cfg                 *config.LogServer
	net                 ofnet.Net
	httpRouter          *gin.Engine
	handlerFuncRouteMap map[uint32]logHandler
	doneChan            chan struct{}
	logMagChan          chan *logMessage
}

func NewLogServer(router *gin.Engine) *LogServer {
	l := &LogServer{
		cfg:        config.GetLogServer(),
		httpRouter: router,
		doneChan:   make(chan struct{}),
		logMagChan: make(chan *logMessage, 200),
	}
	log.NewClientLog()

	var err error
	l.net, err = ofnet.NewNet("tcp", l.cfg.GetOuterAddr(), log.ClientLog)
	if err != nil {
		panic(err)
	}

	l.routerInit()
	go l.logMainLoop()
	return l
}

func (g *LogServer) RunLogServer() error {
	for {
		conn, err := g.net.Accept()
		if err != nil {
			return err
		}
		conn.SetServerTag("LogServer")
		log.ClientLog.Debugf("LogServer accepted new connection: %s", conn.RemoteAddr())
		go g.NewSession(conn)
	}
}

func (g *LogServer) NewSession(conn ofnet.Conn) {
	defer conn.Close()
	authenticated := false
	for {
		select {
		case <-g.doneChan:
			return
		default:
		}
		msg, err := conn.Read()
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) {
				log.ClientLog.Errorf("%s", err)
			}
			return
		}
		if !authenticated {
			authenticated = g.login(conn, msg)
			continue
		}
		select {
		case g.logMagChan <- &logMessage{conn: conn, msg: msg}:
		case <-g.doneChan:
			return
		}
	}
}

func (g *LogServer) Close() {
	_ = g.net.Close()
	close(g.doneChan)
}

type logMessage struct {
	conn ofnet.Conn
	msg  *alg.GameMsg
}
