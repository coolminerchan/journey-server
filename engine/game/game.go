package game

import (
	"errors"
	"fmt"
	"gucooing/lolo/pkg/cache"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	pb "google.golang.org/protobuf/proto"

	"gucooing/lolo/config"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/pkg/ofnet"
	"gucooing/lolo/protocol/proto"
)

type Game struct {
	studio              studioSessions
	beachPairs          studioSessions
	sandbagDirty        map[uint32]string
	rankSeasonsCache    map[uint32]rankCacheEntry
	loginInventories    map[*model.Player]*loginInventory
	mp                  *multiplayerState
	dailyMailDay        string
	dailyMailRetryAt    time.Time
	multiplayerActions  map[uint32]*multiplayerInvitation
	router              *gin.Engine // http 服务器
	gateTaskChan        chan GateTask
	userMap             map[uint32]*model.Player
	handlerFuncRouteMap map[uint32]HandlerFunc
	botCache            *cache.Cache[uint32, BotInterface]
	onlyUserId          atomic.Uint32
	wordInfo            *WordInfo
	worldTask           *model.WorldTask
	fireworks           *fireworksScheduler
	hostEvents          *hostEvents
	chatInfo            *ChatInfo
	checkPlayerTimer    *time.Timer
	gmChan              chan bool
	doneChan            chan struct{}
	closedChan          chan struct{}
	closeOnce           sync.Once
	shutdownErr         error
	onlineStatus        *onlineStatusPublisher
	mailAdmin           *mailAdminBridge
}

type GateTask interface {
	UserID() uint32
}

// 玩家消息
type PlayerMsg struct {
	UserId uint32
	UUID   string
	Conn   ofnet.Conn
	*alg.GameMsg
}

func (p *PlayerMsg) UserID() uint32 { return p.UserId }

// 下线指定玩家
type KillPlayer struct {
	UserId     uint32
	UUID       string
	Reason     proto.PlayerOfflineReason // 下线原因
	KillPlayer bool                      // 是否完整下线玩家
}

func (k *KillPlayer) UserID() uint32 { return k.UserId }

// ErrPlayerOffline 目标玩家不在线(未加载到内存),操作未执行。
var ErrPlayerOffline = errors.New("玩家不在线")

// FuncTask 通用玩家任务:把"对在线玩家的操作"投递到 game 主循环上串行执行,
// 让 GM/HTTP/bot 回调等外部 goroutine 无需加锁即可安全操作 Player。
type FuncTask struct {
	UserId uint32
	Fn     func(s *model.Player) (any, error) // 在主循环上执行,可直接读写 Player,返回结果与错误
	reply  chan funcTaskResult                // 非nil时回传执行结果
}

// funcTaskResult FuncTask 的执行结果
type funcTaskResult struct {
	msg any
	err error
}

func (f *FuncTask) UserID() uint32 { return f.UserId }

func NewGame(router *gin.Engine) *Game {
	conf := config.GetGame()
	model.SetFullAccess(conf.OpenAllAccounts() || conf.EntranceMode == "full")
	log.NewGame()
	if err := model.LoadArchivedGardens(filepath.Join(config.GetResources().DataPath, "ArchivedGardens.json")); err != nil {
		log.Game.Errorf("加载家园收藏失败: %v", err)
	}
	g := &Game{
		mp:           newMultiplayerState(),
		router:       router,
		worldTask:    model.NewWorldTask(),
		gateTaskChan: make(chan GateTask, conf.MsgChanSize),
		userMap:      make(map[uint32]*model.Player, 1000),
		doneChan:     make(chan struct{}),
		closedChan:   make(chan struct{}),
		botCache:     cache.New[uint32, BotInterface](0),
	}
	g.newRouter()
	router.POST("/dispatch/studio/v1", g.studioHTTP)
	router.POST("/dispatch/beach/v1", g.beachHTTP)
	if publisher, err := onlineStatusFromEnvironment(); err != nil {
		log.Game.Errorf("本地在线玩家视图未启用: %v", err)
	} else {
		g.onlineStatus = publisher
	}
	if bridge, err := mailAdminFromEnvironment(g); err != nil {
		log.Game.Errorf("私用邮件接口未启用: %v", err)
	} else {
		g.mailAdmin = bridge
	}
	if scheduler, err := newFireworksScheduler(conf.Fireworks, filepath.Join(config.GetResources().DataPath, "FireworksScheduleState.json"), time.Now()); err != nil {
		log.Game.Errorf("烟花调度未启动: %v", err)
	} else {
		g.fireworks = scheduler
	}
	// 初始化场景配置
	model.ChannelTick = time.Duration(alg.MaxInt(int(model.ChannelTick.Milliseconds()), gdconf.GetConstant().ChannelTick)) * time.Millisecond
	model.OneSTickCount = int64(time.Second / model.ChannelTick)

	if g.mailAdmin != nil {
		clock, step := g.worldTask.SceneClock()
		var err error
		g.hostEvents, err = openHostEvents(filepath.Join(config.GetResources().DataPath, "HostEvents.json"), time.Now().Unix(), clock, step)
		if err != nil {
			log.Game.Errorf("烟花与公告操作台未启动: %v", err)
		}
	}
	g.dailyMailTick(time.Now())
	go g.gameMainLoop()
	return g
}

// 游戏主线程
func (g *Game) gameMainLoop() {
	runtime.LockOSThread()
	g.checkPlayerTimer = time.NewTimer(3 * time.Minute) // 3分钟检查一次玩家
	syncWorldTimer := time.NewTimer(model.ChannelTick)
	gameplayTimer := time.NewTicker(time.Second)
	var nextPresence time.Time
	defer gameplayTimer.Stop()
	defer g.onlineStatus.close()
	defer g.mailAdmin.close()
	defer close(g.closedChan)
	defer func() {
		defer runtime.UnlockOSThread()
		defer g.checkPlayerTimer.Stop()
		defer syncWorldTimer.Stop()
		log.Game.Info("game主线程停止")
		if err := recover(); err != nil {
			g.shutdownErr = fmt.Errorf("game loop stopped: %v", err)
			log.Game.Error("----------------------------------------------------------------------------")
			log.Game.Error("出现未知错误请将当前控制台信息粘贴到 https://github.com/coolminerchan/journey-desk/issues 进行反馈")
			log.Game.Error("!!! GAME MAIN LOOP PANIC !!!")
			log.Game.Errorf("error: %s", err)
			log.Game.Errorf("Stack trace: %s", string(debug.Stack()))
			log.Game.Error("----------------------------------------------------------------------------")
		}
		g.closeOnce.Do(func() { close(g.doneChan) })
		// No game tasks can mutate players after this loop exits. Finish queued
		// writes before taking the final snapshot of every loaded player.
		g.mpShutdown()
		db.StopPersist()
		saved, failed := 0, 0
		fmt.Printf("[save-progress] %d %d %d\n", saved, failed, len(g.userMap))
		for _, player := range g.userMap {
			if err := player.SavePlayerAndWait(); err != nil {
				failed++
				g.shutdownErr = errors.Join(g.shutdownErr, fmt.Errorf("save player %d: %w", player.UserId, err))
				log.Game.Errorf("UserId:%v shutdown save failed:%s", player.UserId, err)
			}
			saved++
			fmt.Printf("[save-progress] %d %d %d\n", saved-failed, failed, len(g.userMap))
			g.send(player, 0, &proto.PlayerOfflineRsp{
				Status: proto.StatusCode_StatusCode_Ok,
				Reason: proto.PlayerOfflineReason_PlayerOfflineReason_ServerShutdown,
			})
			g.kickPlayer(player)
		}
		log.Game.Info("game退出完成")
	}()
	for {
		select {
		case <-g.doneChan:
			return
		case <-syncWorldTimer.C:
			g.worldTask.Tick()
			g.tickRooms()
			g.tickLoginInventories(time.Now())
			syncWorldTimer.Reset(model.ChannelTick)
		case now := <-gameplayTimer.C:
			if g.mailAdmin != nil {
				g.mailAdmin.deliverWardrobes(now)
			}
			if g.onlineStatus != nil {
				g.onlineStatus.publish(g.onlineStatusSample(now))
			}
			g.mpTick(now)
			g.dailyMailTick(now)
			g.activityPolicyTick()
			g.scheduledFireworks(now)
			presenceDue := !now.Before(nextPresence)
			if presenceDue {
				nextPresence = now.Add(3 * time.Minute)
				g.drawLocalKoi(now)
			}
			for _, player := range g.userMap {
				if player.Online && !player.NetFreeze {
					g.ensureVitalityRecovery(player, now, true)
					g.ensureMapDailyActivation(player, 0, now, true)
					g.ensureDailyQuestActivation(player, now, true)
					g.dailyQuestNotice(player, now, false)
					g.ensureRandomTaskActivation(player, now, true)
					g.randomTaskNotice(player, now, false)
					if player.Activities != nil && player.Activities.LastLoginDay != model.ActivityDay(now) {
						g.activityLogin(player)
					}
					g.settleFishing(player, now)
					g.settleLife(player)
					if presenceDue {
						g.trackReferral(player, now, false)
						if changed, code := player.SettleKoi(now); code == 1 && len(changed) > 0 {
							g.notifyCommittedRewards(player, changed)
						}
					}
					if player.ActivityDirty {
						g.activityNotices(player)
					}
				}
			}
		case task := <-g.gateTaskChan:
			g.gateTask(task)
		case <-g.checkPlayerTimer.C:
			g.checkPlayer()
		}
	}
}

func (g *Game) gateTask(task GateTask) {
	switch t := task.(type) {
	case *PlayerMsg:
		g.routeHandle(t.Conn, t.UserId, t.UUID, t.GameMsg)
	case *KillPlayer:
		g.donePlayer(t)
	case *FuncTask:
		g.funcTask(t)
	case *eventTask:
		g.eventCommand(t)
	case *adminMailNotice:
		for _, row := range t.Rows {
			if p := g.userMap[row.UserID]; p != nil && p.Online && !p.NetFreeze {
				g.receiveMailNotice(p, row)
			}
		}
	}
}

// funcTask 在主循环上执行外部投递的玩家操作。
func (g *Game) funcTask(t *FuncTask) {
	player := g.GetUser(t.UserId)
	if player == nil {
		if t.reply != nil {
			t.reply <- funcTaskResult{err: ErrPlayerOffline}
		}
		return
	}
	msg, err := t.Fn(player)
	if t.reply != nil {
		t.reply <- funcTaskResult{msg: msg, err: err}
	}
}

func (g *Game) send(s *model.Player, packetId uint32, payloadMsg pb.Message) {
	if s.NetFreeze {
		return
	}
	if notice, ok := payloadMsg.(*proto.PackNotice); ok && notice.Status == proto.StatusCode_StatusCode_Ok {
		if state := g.loginInventories[s]; state != nil {
			// A normal inventory delta is newer and already visible. Never send
			// the login copy of this same item on a later gameplay refresh.
			for _, row := range notice.Items {
				delete(state.pending, loginKey(row))
			}
		}
	}
	s.Conn.Send(packetId, payloadMsg)
}

func (g *Game) GetUser(userId uint32) *model.Player {
	player, ok := g.userMap[userId]
	if !ok {
		return nil
	}
	return player
}

func (g *Game) checkPlayer() {
	defer g.checkPlayerTimer.Reset(3 * time.Minute)
	playerList := make([]*model.Player, 0)
	for _, player := range g.userMap {
		g.settleLife(player)
		if player.IsOffline() {
			if err := player.SavePlayerAndWait(); err != nil {
				log.Game.Errorf("cannot evict unsaved player %v: %v", player.UserId, err)
				continue
			}
			g.kickPlayer(player)
			playerList = append(playerList, player)
			continue
		}
		if player.IsSave() {
			player.SavePlayer()
		}
	}
	for _, player := range playerList {
		delete(g.userMap, player.UserId)
	}
}

// gate侧通知下线
func (g *Game) donePlayer(k *KillPlayer) {
	player := g.GetUser(k.UserId)
	if player == nil || !player.Online ||
		player.LoginUUID != k.UUID {
		return
	}
	g.offlinePlayer(player, k.Reason)
	if k.KillPlayer {
		player.Online = false
		// 退出世界
		g.getWordInfo().killScenePlayer(player)
		// 退出聊天频道
		g.getChatInfo().killChannelUser(player)
		log.Game.Debugf("玩家:%v 离线", player.UserId)
	}
}

// 仅做客户端下线
func (g *Game) offlinePlayer(player *model.Player, reason proto.PlayerOfflineReason) {
	player2 := g.GetUser(player.UserId)
	if player2 == nil || !player2.Online ||
		player.LoginUUID != player2.LoginUUID || player.NetFreeze {
		return
	}
	if reason != proto.PlayerOfflineReason_PlayerOfflineReason_None {
		g.send(player, 0, &proto.PlayerOfflineRsp{
			Status:             proto.StatusCode_StatusCode_Ok,
			Reason:             reason,
			ServerNextOpenTime: 0,
		})
	}
	g.trackReferral(player, time.Now(), false)
	delete(g.loginInventories, player)
	if player.Conn != nil {
		player.Conn.Close()
	}
	g.mpRemove(player.UserId, false)
	player.NetFreeze = true
	// A frozen connection is no longer visible in its room. Keep the cached
	// scene/position for reconnect, but notify peers now rather than waiting for
	// the multi-minute player-cache expiry.
	g.getWordInfo().detachScenePlayer(player)
	g.getChatInfo().killChannelUser(player)
	if err := player.SavePlayer(); err != nil {
		log.Game.Errorf("disconnect save %v: %v", player.UserId, err)
	}
}

// 彻底移除玩家
func (g *Game) kickPlayer(player *model.Player) {
	player2 := g.GetUser(player.UserId)
	if player2 == nil || !player2.Online ||
		player.LoginUUID != player2.LoginUUID {
		return
	}
	g.mpRemove(player.UserId, false)
	g.studio.logout(player)
	g.beachPairs.logout(player)
	player.Online = false
	// 退出世界
	g.getWordInfo().killScenePlayer(player)
	// 退出聊天频道
	g.getChatInfo().killChannelUser(player)
	log.Game.Debugf("玩家:%v 离线", player.UserId)
}

func (g *Game) GetGateTask() chan GateTask {
	return g.gateTaskChan
}

// PostPlayerFunc 投递一个针对在线玩家的操作到 game 主循环异步执行(不等待结果)。
// 仅供非主循环 goroutine(GM/HTTP/bot 回调等)调用;严禁在主循环内部调用,否则可能自锁。
func (g *Game) PostPlayerFunc(userId uint32, fn func(s *model.Player)) {
	g.gateTaskChan <- &FuncTask{UserId: userId, Fn: func(s *model.Player) (any, error) {
		fn(s)
		return nil, nil
	}}
}

// InvokePlayerFunc 投递操作并等待主循环执行完成,返回 fn 的结果与错误。
// 玩家不在线时返回 ErrPlayerOffline;timeout<=0 表示一直等待。
// 阻塞的是调用方 goroutine,不是主循环。仅供非主循环 goroutine 调用。
func (g *Game) InvokePlayerFunc(userId uint32, fn func(s *model.Player) (any, error), timeout time.Duration) (any, error) {
	reply := make(chan funcTaskResult, 1)
	g.gateTaskChan <- &FuncTask{UserId: userId, Fn: fn, reply: reply}
	if timeout <= 0 {
		res := <-reply
		return res.msg, res.err
	}
	select {
	case res := <-reply:
		return res.msg, res.err
	case <-time.After(timeout):
		return nil, errors.New("game主循环执行超时")
	}
}

func (g *Game) Close() error {
	g.closeOnce.Do(func() { close(g.doneChan) })
	<-g.closedChan
	return g.shutdownErr
}
