package game

import (
	"fmt"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/cmd"
	"maps"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	pb "google.golang.org/protobuf/proto"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

type ChannelInfo struct {
	beachScreen          channelScreen
	crews                map[uint32]*studioCrew
	studio               studioRoom
	studioRenderPending  bool
	chessTables          map[int64]*chessTable
	publicFurnitureState plazaFurnitureState
	plazaRequests        chan *plazaFurnitureRequest
	fireLock             sync.RWMutex
	fires                map[uint32]*proto.CampFire
	nextFire             uint32
	noticeChan           chan pb.Message
	game                 *Game
	channelType          int                                   // 房间类型
	SceneInfo            *SceneInfo                            // 所属场景
	ChannelId            uint32                                // 房间号
	ChannelLabel         uint32                                // 创建时解析的可见房间标签
	allPlayer            map[uint32]*ScenePlayer               // 当前房间的全部玩家
	playerNum            int64                                 // 玩家数
	weatherType          proto.WeatherType                     // 天气
	todSeq               int64                                 // 时间段
	doneChan             chan struct{}                         // done
	sceneSyncDatas       []*proto.SceneSyncData                // 一个tick中待同步的内容
	sceneServerDatas     map[uint32]*proto.ServerSceneSyncData // 一个tick中玩家变动内容
	chatChannel          *ChatChannel                          // 当前场景的聊天房间
	sceneGardenData      *model.SceneGardenData                // 花园信息
	chaiInfoMap          map[uint32]*proto.ChairInfo           // 座位信息
	// chan
	addScenePlayerChan   chan *ScenePlayer             // 玩家进入通道
	delScenePlayerChan   chan *ScenePlayer             // 玩家退出通道
	addSceneSyncDataChan chan *proto.SceneSyncData     // 同步器通道
	serverSceneSyncChan  chan *ServerSceneSyncCtx      // 服务端场景同步通道
	actionSyncChan       chan *ActionSyncCtx           // action同步通道
	interActionSyncChan  chan *InterActionCtx          // 玩家交互同步通道
	gardenFurnitureChan  chan *SceneGardenFurnitureCtx // 家具通道
	chairSyncChan        chan *ChairSyncCtx            // 交换同步通道
}

func (s *SceneInfo) newChannelInfo(channelId uint32, channelType int) *ChannelInfo {
	return s.newChannelInfoWithLabel(channelId, channelType, s.game.channelLabel(s.SceneId, channelId))
}
func (s *SceneInfo) newChannelInfoWithLabel(channelId uint32, channelType int, label uint32) *ChannelInfo {
	garden := model.PublicSceneGardenData(s.SceneId)
	if channelType == model.ChannelTypePrivate {
		garden = model.GetSceneGardenData(channelId, s.SceneId)
	}
	info := &ChannelInfo{
		game: s.game,

		SceneInfo:       s,
		ChannelId:       channelId,
		ChannelLabel:    label,
		channelType:     channelType,
		allPlayer:       make(map[uint32]*ScenePlayer),
		playerNum:       0,
		weatherType:     proto.WeatherType_WeatherType_Sunny,
		chatChannel:     newChatChannel(),
		sceneGardenData: garden,
		chaiInfoMap:     make(map[uint32]*proto.ChairInfo),
		doneChan:        make(chan struct{}),

		sceneSyncDatas:   make([]*proto.SceneSyncData, 0, 100),
		sceneServerDatas: make(map[uint32]*proto.ServerSceneSyncData),
	}

	info.chatChannel.doneChan = info.doneChan
	info.chatChannel.Type = proto.ChatChannelType_ChatChannelType_ChatChannelDefault
	info.chatChannel.channelId = channelId
	info.chatChannel.sceneId = s.SceneId

	info.chatChannel.useGameLoop()

	return info
}

func (c *ChannelInfo) Close() {
	close(c.doneChan)
}

func (c *ChannelInfo) getAllPlayer() map[uint32]*ScenePlayer {
	if c.allPlayer == nil {
		c.allPlayer = make(map[uint32]*ScenePlayer)
	}
	return c.allPlayer
}

func (c *ChannelInfo) PlayerNum() int64 {
	return c.playerNum
}

func (c *ChannelInfo) sendAllPlayer(packetId uint32, payloadMsg pb.Message) {
	c.sendAllExcept(0, packetId, payloadMsg)
}

func (c *ChannelInfo) sendAllExcept(exclude, packetId uint32, payloadMsg pb.Message) {
	cmdId := cmd.Get().GetCmdIdByProtoObj(payloadMsg)
	bodyByte, err := pb.Marshal(payloadMsg)
	if err != nil {
		log.Gate.Errorf("sendAllPlayer marshal data err: %v\n", err)
		return
	}
	for _, player := range c.getAllPlayer() {
		if player.NetFreeze || player.UserId == exclude { // 网络冻结排除
			continue
		}
		player.Conn.SendBin(packetId, cmdId, bodyByte)
	}
}

func (c *ChannelInfo) sendPlayer(player *ScenePlayer, packetId uint32, payloadMsg pb.Message) {
	player.Conn.Send(packetId, payloadMsg)
}

// Scene changes run on the game loop, which also owns Player and the garden.
// A room tick only has work for occupied rooms or pending deliveries.
func (g *Game) tickRooms() {
	if g.wordInfo == nil {
		return
	}
	for _, scene := range g.wordInfo.allScene {
		for _, room := range scene.allChannel {
			if room != nil && (room.playerNum > 0 || len(room.sceneServerDatas) > 0 || len(room.sceneSyncDatas) > 0) {
				room.channelTick()
			}
		}
	}
}

// Queues can be supplied by replay consumers. Live rooms dispatch directly
// on the game loop so no player pointer crosses a goroutine boundary.
func (c *ChannelInfo) notify(msg pb.Message) { roomEvent(c.noticeChan, msg, c.broadcast) }

func roomEvent[T any](queue chan T, v T, action func(T)) {
	if queue != nil {
		queue <- v
		return
	}
	action(v)
}
func (c *ChannelInfo) enterRoom(p *ScenePlayer) { c.addPlayer(p) }
func (c *ChannelInfo) collectSync(data *proto.SceneSyncData) {
	c.sceneSyncDatas = append(c.sceneSyncDatas, data)
}
func (c *ChannelInfo) broadcast(msg pb.Message) { c.sendAllPlayer(0, msg) }

func (c *ChannelInfo) channelTick() {
	c.flushStudioModels()
	c.tickChess(time.Now())
	if removed := c.expireCampFires(time.Now()); len(removed) > 0 {
		c.sendAllPlayer(0, &proto.RemoveCampFireNotice{Status: 1, CampFireId: removed})
	}
	// 天气更新 按小时更新
	if weather := c.game.worldTask.Weather(); weather != c.weatherType {
		c.weatherType = weather
		c.SceneWeatherChangeNotice()
	}
	// 时间更新
	if todSeq := c.game.worldTask.TodSeq(); todSeq != c.todSeq {
		c.todSeq = todSeq
		c.serverSceneSync(&ServerSceneSyncCtx{
			ActionType: proto.SceneActionType_SceneActionType_TodUpdate,
		})
	}

	// 场景自动化更新
	// 场景变化同步
	if len(c.sceneSyncDatas) > 0 {
		notice := &proto.PlayerSceneSyncDataNotice{
			Status: proto.StatusCode_StatusCode_Ok,
			Data:   c.sceneSyncDatas,
		}
		c.sendAllPlayer(0, notice)
		c.sceneSyncDatas = make([]*proto.SceneSyncData, 0)
	}
	// 玩家变化同步
	if len(c.sceneServerDatas) > 0 {
		notice := &proto.ServerSceneSyncDataNotice{
			Status: proto.StatusCode_StatusCode_Ok,
			Data:   make([]*proto.ServerSceneSyncData, 0),
		}
		for _, data := range c.sceneServerDatas {
			alg.AddList(&notice.Data, data)
		}
		c.sendAllPlayer(0, notice)
		c.sceneServerDatas = make(map[uint32]*proto.ServerSceneSyncData)
	}
}

func (c *ChannelInfo) addPlayer(scenePlayer *ScenePlayer) bool {
	if scenePlayer == nil || scenePlayer.NetFreeze || !scenePlayer.Online || scenePlayer.Player.NetFreeze {
		return false
	}
	list := c.getAllPlayer()
	if previous, ok := list[scenePlayer.UserId]; !ok {
		c.playerNum++
	} else if previous != scenePlayer {
		c.removePublicFurniture(previous)
		c.dropStudio(previous.UserId)
		previous.studioVisit = 0
		// A new connection may arrive before the queued old leave. Peers must
		// replace the avatar in leave/enter order, while the room count stays one.
		c.serverSceneSync(&ServerSceneSyncCtx{ScenePlayer: previous, ActionType: proto.SceneActionType_SceneActionType_Leave})
	}
	scenePlayer.channelInfo = c
	if previous := list[scenePlayer.UserId]; previous != scenePlayer {
		scenePlayer.studioHolding = false
		scenePlayer.studioRefreshPending = false
	}
	list[scenePlayer.UserId] = scenePlayer
	// 通知包
	// The owner-only batch resets settled objects under one owner. In a
	// public room with visitor objects the per-player snapshot must be last.
	hasVisitors := c.channelType == model.ChannelTypePublic && c.publicFurnitureState.hasPlacements()
	hasStudio := c.studio.count() > 0
	if c.SceneInfo.SceneId == 9999 && hasVisitors && !hasStudio {
		c.sendPlayer(scenePlayer, 0, c.gardenFurnitureSnapshot(scenePlayer.UserId))
	}
	c.SceneDataNotice(scenePlayer)
	if c.SceneInfo.SceneId == 9999 && !hasVisitors && !hasStudio {
		c.sendPlayer(scenePlayer, 0, c.gardenFurnitureSnapshot(scenePlayer.UserId))
	}
	if c.channelType == model.ChannelTypePublic {
		c.syncPublicHands(scenePlayer)
	}
	c.serverSceneSync(&ServerSceneSyncCtx{
		ScenePlayer: scenePlayer,
		ActionType:  proto.SceneActionType_SceneActionType_Enter,
	})

	roomEvent(c.chatChannel.addUserChan, c.game.getChatInfo().getChannelSceneUser(scenePlayer.Player), c.chatChannel.addUser)
	return true
}

func (c *ChannelInfo) delPlayer(scenePlayer *ScenePlayer) {
	list := c.getAllPlayer()
	if scenePlayer == nil || list[scenePlayer.UserId] != scenePlayer {
		return
	}
	c.playerNum--
	if c.playerNum == 0 {
		c.beachScreen = channelScreen{}
	}
	c.leaveChess(scenePlayer.UserId)
	delete(list, scenePlayer.UserId)
	c.removePublicFurniture(scenePlayer)
	c.dropStudio(scenePlayer.UserId)
	scenePlayer.studioVisit = 0
	c.serverSceneSync(&ServerSceneSyncCtx{
		ScenePlayer: scenePlayer,
		ActionType:  proto.SceneActionType_SceneActionType_Leave,
	})

	if c.channelType == model.ChannelTypePrivate && scenePlayer.UserId != c.ChannelId { // 移除访客家具
		c.sceneGardenData.RemoveFurniture(scenePlayer.Player, c.ChannelId, 0, false)
	}
	if _, ok := c.chaiInfoMap[scenePlayer.UserId]; ok { // 移除交互
		delete(c.chaiInfoMap, scenePlayer.UserId)
	}
	roomEvent(c.chatChannel.delUserChan, scenePlayer.UserId, c.chatChannel.delUser)
}

// 通知客户端场景信息
func (c *ChannelInfo) SceneDataNotice(scenePlayer *ScenePlayer) {
	notice := &proto.SceneDataNotice{
		Status: proto.StatusCode_StatusCode_Ok,
		Data:   nil,
	}
	defer c.sendPlayer(scenePlayer, 0, notice)
	data := c.GetPbSceneData(scenePlayer)
	if data == nil {
		str, _ := sonic.MarshalString(c)
		log.Game.Errorf("玩家场景信息异常|场景快照:%s", str)
		notice.Status = proto.StatusCode_StatusCode_CantJoinPlayerCurrentSceneChannel
		return
	}
	notice.Data = data
}

// 服务端场景同步上下文
type ServerSceneSyncCtx struct {
	ScenePlayer *ScenePlayer
	ActionType  proto.SceneActionType
	CharacterId uint32 // 需要更新的角色id
}

func (c *ChannelInfo) serverSceneSync(ctx *ServerSceneSyncCtx) {
	if c.sceneServerDatas == nil {
		c.sceneServerDatas = make(map[uint32]*proto.ServerSceneSyncData)
	}
	getPlayerData := func(userId uint32) *proto.ServerSceneSyncData {
		pd, ok := c.sceneServerDatas[userId]
		if !ok {
			pd = &proto.ServerSceneSyncData{
				PlayerId:   userId,
				ServerData: make([]*proto.SceneServerData, 0),
			}
			c.sceneServerDatas[userId] = pd
		}
		return pd
	}
	var playerData *proto.ServerSceneSyncData
	if ctx.ScenePlayer == nil {
		playerData = getPlayerData(0)
	} else {
		playerData = getPlayerData(ctx.ScenePlayer.UserId)
	}

	serverData := &proto.SceneServerData{
		ActionType: ctx.ActionType,
		Player:     new(proto.ScenePlayer),
	}
	alg.AddList(&playerData.ServerData, serverData)
	switch ctx.ActionType {
	case proto.SceneActionType_SceneActionType_Enter: // 进入场景
		serverData.Player = c.GetPbScenePlayer(ctx.ScenePlayer)
	case proto.SceneActionType_SceneActionType_Leave: // 退出场景
	case proto.SceneActionType_SceneActionType_UpdateCharacterDead:
		if row := ctx.NewTeamSceneCharacter(serverData); row != nil && ctx.ScenePlayer.CurScene != nil {
			row.IsDead = ctx.ScenePlayer.CurScene.GetScenePlayerInfo().JourneyDown(ctx.CharacterId)
		}
	case proto.SceneActionType_SceneActionType_UpdateEquip: /*更新装备*/
		sceneCharacter := ctx.NewTeamSceneCharacter(serverData)
		ctx.ScenePlayer.CurScene.GetScenePlayerInfo().UpdateCharacterEquip(sceneCharacter)
	case proto.SceneActionType_SceneActionType_UpdateFashion, /*更新服装*/
		proto.SceneActionType_SceneActionType_UpdateTeam,       /*更新队伍*/
		proto.SceneActionType_SceneActionType_UpdateAppearance: /*更新外观*/
		serverData.Player = &proto.ScenePlayer{
			PlayerId: ctx.ScenePlayer.UserId,
			Team:     ctx.ScenePlayer.CurScene.GetScenePlayerInfo().GetPbSceneTeam(),
		}
	case proto.SceneActionType_SceneActionType_UpdateNickname: // 更新昵称
		basic, ok := db.GetGameBasic(ctx.ScenePlayer.UserId)
		if !ok {
			log.Game.Errorf("UserId:%v func serverSceneSync 获取玩家基础数据失败:玩家不存在", ctx.ScenePlayer.UserId)
			return
		}
		serverData.Player = &proto.ScenePlayer{
			PlayerId:   ctx.ScenePlayer.UserId,
			PlayerName: basic.NickName,
		}
	case proto.SceneActionType_SceneActionType_TodUpdate: /* 时间更新*/
		serverData.TodTime = c.game.worldTask.TodTime()
	case proto.SceneActionType_SceneActionType_UpdateMusicalItem: // 乐器更新
		ctx.ScenePlayer.UpdateMusicalItem(serverData.Player)
	case proto.SceneActionType_SceneActionType_UpdateCharacterLv, // 角色升级
		proto.SceneActionType_SceneActionType_UpdateCharacterBreakLv, // 角色突破升阶
		proto.SceneActionType_SceneActionType_UpdateCharacterStar:    // 角色升星
		sceneCharacter := ctx.NewTeamSceneCharacter(serverData)
		ctx.ScenePlayer.CurScene.GetScenePlayerInfo().UpdateCharacterBasic(sceneCharacter)
	case proto.SceneActionType_SceneActionType_UpdataPet: // 更新宠物
		ctx.ScenePlayer.UpdatePet(serverData.Player)
	}
}

func (ctx *ServerSceneSyncCtx) NewTeamSceneCharacter(serverDate *proto.SceneServerData) *proto.SceneCharacter {
	teamInfo := ctx.ScenePlayer.GetTeamModel().GetTeamInfo()
	info := &proto.SceneCharacter{
		CharId: ctx.CharacterId,
	}
	if serverDate.Player.Team == nil {
		serverDate.Player.Team = new(proto.SceneTeam)
	}
	switch ctx.CharacterId {
	case teamInfo.Char1:
		serverDate.Player.Team.Char1 = info
	case teamInfo.Char2:
		serverDate.Player.Team.Char2 = info
	case teamInfo.Char3:
		serverDate.Player.Team.Char3 = info
	default:
		return nil
	}
	return info
}

type SceneGardenFurnitureCtx struct {
	Status         *proto.StatusCode
	Remove         bool                          // 删除家具
	ScenePlayer    *ScenePlayer                  // 操作玩家
	FurnitureInfo  *proto.FurnitureDetailsInfo   // 添加的家具信息
	FurnitureInfos []*proto.FurnitureDetailsInfo // 覆盖式更新家具
	AllUpdate      bool                          // 是否覆盖更新
	FurnitureId    int64                         // 删除的家具信息
	CharacterId    uint32                        // 摆放/移除的角色
}

// 花园家具更新
func (c *ChannelInfo) applyOwnerLayout(ctx *SceneGardenFurnitureCtx) proto.StatusCode {
	home := c.sceneGardenData
	before := maps.Clone(home.GardenFurnitureInfoMap)
	code := ctx.ScenePlayer.Player.EditHome(home, func(next *model.SceneGardenData, p *model.Player) proto.StatusCode {
		if ctx.Remove {
			if before[ctx.FurnitureId] == nil {
				return proto.StatusCode_StatusCode_BadReq
			}
			next.RemoveFurniture(p, c.ChannelId, ctx.FurnitureId, false)
			return 1
		}
		incoming := ctx.FurnitureInfos
		if ctx.AllUpdate {
			for id := range before {
				next.RemoveFurniture(p, c.ChannelId, id, false)
			}
		} else {
			incoming = []*proto.FurnitureDetailsInfo{ctx.FurnitureInfo}
		}
		seen := map[int64]bool{}
		for _, row := range incoming {
			if row == nil || row.FurnitureId <= 0 || row.FurnitureItemId == 0 || seen[row.FurnitureId] {
				return proto.StatusCode_StatusCode_BadReq
			}
			seen[row.FurnitureId] = true
			if old := before[row.FurnitureId]; old != nil {
				if old.FurnitureItemId != row.FurnitureItemId {
					return proto.StatusCode_StatusCode_BadReq
				}
				if !ctx.AllUpdate {
					next.RemoveFurniture(p, c.ChannelId, row.FurnitureId, false)
				}
			} else if !p.GetItemModel().CheckFurnitureItem(row.FurnitureItemId) {
				return proto.StatusCode_StatusCode_FurnitureNumLimit
			}
			next.AddFurniture(p, c.ChannelId, row, false)
		}
		return 1
	})
	if code != 1 {
		return code
	}
	for id := range before {
		if home.GardenFurnitureInfoMap[id] == nil {
			c.releaseFurnitureSeats(id)
		}
	}
	if ctx.AllUpdate {
		c.GardenFurnitureBatchUpdateNotice(ctx.ScenePlayer)
	} else if ctx.Remove {
		c.broadcast(&proto.SceneGardenFurnitureRemoveNotice{Status: 1, FurnitureId: ctx.FurnitureId, ItemId: before[ctx.FurnitureId].FurnitureItemId})
	} else {
		c.broadcast(&proto.SceneGardenFurnitureUpdateNotice{Status: 1, FurnitureInfo: ctx.FurnitureInfo})
	}
	return 1
}

func (c *ChannelInfo) dispatchGarden(status *proto.StatusCode, ctx *SceneGardenFurnitureCtx) {
	if c.gardenFurnitureChan != nil {
		c.gardenFurnitureChan <- ctx
		return
	}
	ctx.Status = status
	c.SceneGardenFurnitureUpdate(ctx)
}

func (c *ChannelInfo) SceneGardenFurnitureUpdate(ctx *SceneGardenFurnitureCtx) {
	if c.sceneGardenData == nil || c.sceneGardenData.ReadOnly {
		if ctx.Status != nil {
			*ctx.Status = proto.StatusCode_StatusCode_BadReq
		}
		return
	}
	if ctx.CharacterId == 0 && (ctx.AllUpdate || ctx.ScenePlayer.UserId == c.ChannelId) {
		code := proto.StatusCode_StatusCode_BadReq
		if c.sceneGardenData != nil && c.channelType == model.ChannelTypePrivate && ctx.ScenePlayer.UserId == c.ChannelId {
			code = c.applyOwnerLayout(ctx)
		}
		if ctx.Status != nil {
			*ctx.Status = code
		}
		return
	}
	if ctx.Remove { // 移除
		if ctx.FurnitureId != 0 { // 移除家具
			furnitureInfo := c.sceneGardenData.RemoveFurniture(
				ctx.ScenePlayer.Player,
				c.ChannelId, ctx.FurnitureId, true)
			if furnitureInfo != nil { // 移除家具
				c.releaseFurnitureSeats(furnitureInfo.FurnitureId)
				notice := &proto.SceneGardenFurnitureRemoveNotice{
					Status:      proto.StatusCode_StatusCode_Ok,
					FurnitureId: furnitureInfo.FurnitureId,
					ItemId:      furnitureInfo.FurnitureItemId,
					UpdateItems: make([]*proto.ItemDetail, 0),
				}
				c.sendAllPlayer(0, notice)
			}
		}
		if ctx.CharacterId != 0 {
			notice := &proto.GardenPlaceCharacterNotice{
				Status:            proto.StatusCode_StatusCode_Ok,
				RemoveCharacterId: ctx.CharacterId,
			}
			c.sendAllPlayer(0, notice)
		}
	} else if ctx.FurnitureInfo != nil { // 添加家具
		c.sceneGardenData.AddFurniture(
			ctx.ScenePlayer.Player,
			c.ChannelId,
			ctx.FurnitureInfo,
			true,
		)
		notice := &proto.SceneGardenFurnitureUpdateNotice{
			Status:        proto.StatusCode_StatusCode_Ok,
			FurnitureInfo: ctx.FurnitureInfo,
		}
		c.sendAllPlayer(0, notice)
	} else if ctx.CharacterId != 0 { // 摆放角色
		notice := &proto.GardenPlaceCharacterNotice{
			Status:            proto.StatusCode_StatusCode_Ok,
			Character:         c.sceneGardenData.GetScenePlacedCharacter(ctx.CharacterId),
			RemoveCharacterId: 0,
		}
		c.sendAllPlayer(0, notice)
	}
}

func (c *ChannelInfo) gardenFurnitureSnapshot(playerID uint32) *proto.GardenFurnitureBatchUpdateNotice {
	return &proto.GardenFurnitureBatchUpdateNotice{
		Status:            proto.StatusCode_StatusCode_Ok,
		PlayerId:          playerID,
		FurniturePointNum: c.sceneGardenData.FurniturePoints(),
		NewFurnitureList:  c.studioList(),
	}
}

func (c *ChannelInfo) GardenFurnitureBatchUpdateNotice(player *ScenePlayer) {
	if c.studio.count() != 0 {
		c.refreshStudioModels()
		return
	}
	c.sendAllPlayer(0, c.gardenFurnitureSnapshot(player.UserId))
}

// 交互上下文
type ChairSyncCtx struct {
	SyncMsg  pb.Message
	PlayerId uint32
	ChairId  int64
	SeatId   int32
	IsSit    bool
}

func (c *ChannelInfo) seatAvailable(player uint32, chair int64, seat int32) bool {
	if chair == 0 || seat < 0 {
		return false
	}
	if c.sceneGardenData != nil {
		for _, r := range c.sceneGardenData.PlacedCharacterMap {
			if r != nil && r.FurnitureId == chair && r.SeatId == seat {
				return false
			}
		}
	}
	for id, info := range c.chaiInfoMap {
		if info != nil && id != player && info.ChairId == chair && info.SeatId == seat {
			return false
		}
	}
	return true
}
func (c *ChannelInfo) releaseFurnitureSeats(id int64) {
	c.removeChess(id)
	for player, seat := range c.chaiInfoMap {
		if seat != nil && seat.ChairId == id {
			delete(c.chaiInfoMap, player)
			c.broadcast(&proto.SceneSitChairRsp{Status: 1, PlayerId: player, ChairId: id, SeatId: seat.SeatId, IsSit: false})
		}
	}
}

func (c *ChannelInfo) SceneChairSync(ctx *ChairSyncCtx) {
	defer c.sendAllExcept(ctx.PlayerId, 0, ctx.SyncMsg)
	if ctx.IsSit { // 坐？
		c.chaiInfoMap[ctx.PlayerId] = &proto.ChairInfo{
			ChairId:  ctx.ChairId,
			SeatId:   ctx.SeatId,
			PlayerId: ctx.PlayerId,
		}
	} else {
		delete(c.chaiInfoMap, ctx.PlayerId)
	}
}

// action同步上下文
type ActionSyncCtx struct {
	ScenePlayer *ScenePlayer
	ActionId    uint32
}

func (c *ChannelInfo) SendActionNotice(ctx *ActionSyncCtx) {
	notice := &proto.SendActionNotice{
		Status:            proto.StatusCode_StatusCode_Ok,
		ActionId:          ctx.ActionId,
		FromPlayerId:      ctx.ScenePlayer.UserId,
		FromPlayerName:    ctx.ScenePlayer.NickName,
		IsStudy:           false,
		EndTime:           0,
		MultipleNeedCount: 0,
	}
	c.sendAllPlayer(0, notice)
}

type InterActionCtx struct {
	ScenePlayer  *ScenePlayer
	ActionStatus *proto.ScenePlayerActionStatus
	PushType     proto.InterActionPushType
}

func (c *ChannelInfo) SceneInterActionPlayStatusNotice(ctx *InterActionCtx) {
	if ctx.ActionStatus.GetId() == 7001 {
		switch ctx.PushType {
		case proto.InterActionPushType_InterActionPushType_AddKeepingStatus:
			ctx.ScenePlayer.studioHolding = true
		case proto.InterActionPushType_InterActionPushType_RemovingStatus:
			ctx.ScenePlayer.studioHolding = false
		}
	}
	notice := &proto.SceneInterActionPlayStatusNotice{
		Status:       proto.StatusCode_StatusCode_Ok,
		ActionStatus: ctx.ActionStatus,
		PushType:     ctx.PushType,
		PlayerId:     ctx.ScenePlayer.UserId,
	}
	c.sendAllPlayer(0, notice)
}

func (c *ChannelInfo) GetPbSceneData(scenePlayer *ScenePlayer) (info *proto.SceneData) {
	info = &proto.SceneData{
		SceneId:              c.SceneInfo.SceneId,           // ok
		GatherLimits:         make([]*proto.GatherLimit, 0), // ok
		DropItems:            make([]*proto.DropItem, 0),
		Areas:                make([]*proto.AreaData, 0),       // ok
		Collections:          make([]*proto.CollectionData, 0), // ok
		Challenges:           make([]*proto.ChallengeData, 0),
		TreasureBoxes:        make([]*proto.TreasureBoxData, 0), // ok
		Riddles:              make([]*proto.RiddleData, 0),      // TODO 解谜
		Monsters:             make([]*proto.MonsterData, 0),
		EncounterData:        make([]*proto.BattleEncounterData, 0),
		Flags:                make([]*proto.FlagBattleData, 0),
		RegionVoices:         make([]uint32, 0),
		BonFires:             make([]*proto.Bonfire, 0),
		SoccerPosition:       new(proto.SoccerPosition),
		ChairInfoList:        make([]*proto.ChairInfo, 0),         // ok
		Dungeons:             make([]*proto.DungeonData, 0),       // TODO 地牢
		FlagIds:              make([]uint32, 0),                   // ok
		SceneGardenData:      c.sceneGardenData.SceneGardenData(), // ok
		CurrentGatherGroupId: 0,
		Players:              make([]*proto.ScenePlayer, 0), // ok
		ChannelId:            c.ChannelId,                   // ok
		TodTime:              c.game.worldTask.TodTime(),    // ok
		CampFires:            c.campFires(time.Now()),
		WeatherType:          c.weatherType, // ok
		ChannelLabel:         c.ChannelLabel,
		// Fireworks are one-shot scheduled notices, never a perpetual scene
		// snapshot that restarts the show on every home/channel visit.
		FireworksInfo:    nil,
		MpBeacons:        c.game.mpBeaconsFor(c.SceneInfo.SceneId, c.ChannelId),
		NetworkEvent:     make([]*proto.NetworkEventData, 0),
		PlacedCharacters: c.sceneGardenData.PlacedCharacters(), // ok
		MoonSpots:        make([]*proto.MoonSpotData, 0),
		RoomDecorList:    make([]*proto.RoomDecorData, 0),
	}
	// 添加资源点
	c.publicFurnitureState.appendSnapshot(info.SceneGardenData.OtherPlayerFurnitureInfoMap)
	c.studioSnapshot(info.SceneGardenData.OtherPlayerFurnitureInfoMap)
	info.SceneGardenData.LeftLikeNum = scenePlayer.snapshotLikesLeft(time.Now())
	for _, gather := range scenePlayer.GetSceneModel().GetSceneInfo(c.SceneInfo.SceneId).GetGatherLimits() {
		alg.AddList(&info.GatherLimits, gather.GatherLimit())
	}
	// 添加锚点
	for _, area := range scenePlayer.GetSceneModel().GetSceneInfo(c.SceneInfo.SceneId).AreaRecords() {
		alg.AddList(&info.Areas, deviceData(c.SceneInfo.SceneId, area))
	}
	// 添加收集情况
	for _, collectInfo := range scenePlayer.GetSceneModel().GetSceneInfo(c.SceneInfo.SceneId).Collections {
		if len(collectInfo.ItemMap) == 0 {
			continue
		}
		alg.AddList(&info.Collections, collectInfo.CollectionData())
	}
	// 添加宝箱
	for _, treasur := range scenePlayer.GetSceneModel().GetSceneInfo(c.SceneInfo.SceneId).GetTreasurBoxs() {
		alg.AddList(&info.TreasureBoxes, treasur.TreasureBoxData())
	}
	// 添加场景中的玩家
	for _, player := range c.getAllPlayer() {
		alg.AddList(&info.Players, c.GetPbScenePlayer(player))
	}
	// 添加座位信息
	for _, chaiInfo := range c.chaiInfoMap {
		alg.AddList(&info.ChairInfoList, chaiInfo)
	}
	// 副本
	for _, dungeonInfo := range gdconf.GetSceneInfo(c.SceneInfo.SceneId).Info.DungeonInfos {
		alg.AddList(&info.Dungeons, scenePlayer.GetDungeonModel().GetDungeonInScene(c.SceneInfo.SceneId, uint32(dungeonInfo.ID)).DungeonData())
	}
	info.FlagIds = scenePlayer.Player.AvailableFlagIDs(c.SceneInfo.SceneId)
	scenePlayer.replaceSceneFlags(c.SceneInfo.SceneId, info.FlagIds)
	if source := scenePlayer.GetSceneModel().GetSceneInfo(c.SceneInfo.SceneId).Captured; source != nil {
		for _, row := range source.EncounterData {
			if row != nil {
				copy := pb.Clone(row).(*proto.BattleEncounterData)
				if scenePlayer.WorldRunActive(fmt.Sprintf("encounter/%d/%d", c.SceneInfo.SceneId, row.BattleId)) {
					copy.State = 0
				}
				info.EncounterData = append(info.EncounterData, copy)
			}
		}
	}
	info.Flags, info.Challenges, info.Riddles = scenePlayer.Player.CurrentWorldSnapshot(c.SceneInfo.SceneId)
	return
}

func (c *ChannelInfo) GetPbScenePlayer(scenePlayer *ScenePlayer) (info *proto.ScenePlayer) {
	basic, ok := db.GetGameBasic(scenePlayer.UserId)
	if !ok {
		log.Game.Errorf("UserId:%v func GetPbScenePlayer 获取玩家基础数据失败:玩家不存在", scenePlayer.UserId)
		return
	}
	info = &proto.ScenePlayer{
		PlayerId:              scenePlayer.UserId,
		PlayerName:            scenePlayer.NickName,
		Team:                  scenePlayer.CurScene.GetScenePlayerInfo().GetPbSceneTeam(),
		Status:                new(proto.ScenePlayerActionStatus),
		FoodBuffIds:           make([]uint32, 0),
		GlobalBuffIds:         make([]uint32, 0),
		IsBirthday:            basic.BirthdayToday(time.Now()), // 是生日？
		AvatarFrame:           basic.AvatarFrame,               // 头像框
		MusicalItemId:         0,                               // ok
		MusicalItemSource:     0,                               // ok
		MusicalItemInstanceId: 0,                               // ok
		AbyssRank:             0,
		PlayingMusicNote:      nil, // ok
		PhoneCase:             0,
		VehicleItemId:         0,
		PetItemId:             0,  // ok
		PetName:               "", // ok
	}
	scenePlayer.UpdateMusicalItem(info) // 赋值音乐物品
	scenePlayer.UpdatePet(info)         // 赋值宠物
	return
}

func (s *ScenePlayer) UpdateMusicalItem(info *proto.ScenePlayer) {
	if info == nil {
		return
	}
	info.MusicalItemId = s.MusicalItemId                 // 音乐物品id
	info.MusicalItemSource = s.MusicalItemSource         // 音乐来源
	info.MusicalItemInstanceId = s.MusicalItemInstanceId // 音乐实例id
	info.PlayingMusicNote = s.PlayingMusicNote           // 演奏音符
}

func (s *ScenePlayer) UpdatePet(info *proto.ScenePlayer) {
	petInfo, ok := s.GetItemModel().GetItemPetInfoMap()[s.GetSceneModel().GetCurPetInstanceId()]
	if info == nil || !ok {
		return
	}
	info.PetItemId = petInfo.ItemId // 宠物id
	info.PetName = petInfo.Name     // 宠物昵称
}

func (c *ChannelInfo) SceneWeatherChangeNotice() {
	notice := &proto.SceneWeatherChangeNotice{
		Status:      proto.StatusCode_StatusCode_Ok,
		WeatherType: c.weatherType,
	}
	c.sendAllPlayer(0, notice)
}

func (g *Game) SceneActionCharacterUpdate(s *model.Player, t proto.SceneActionType, characterId ...uint32) {
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil || scenePlayer.channelInfo == nil {
		return
	}
	if len(characterId) == 0 {
		roomEvent(scenePlayer.channelInfo.serverSceneSyncChan, &ServerSceneSyncCtx{
			ScenePlayer: scenePlayer,
			ActionType:  t,
		}, scenePlayer.channelInfo.serverSceneSync)
	} else {
		curTeam := s.GetTeamModel().GetTeamInfo()
		for _, id := range characterId {
			if id == curTeam.Char1 || id == curTeam.Char2 || id == curTeam.Char3 {
				roomEvent(scenePlayer.channelInfo.serverSceneSyncChan, &ServerSceneSyncCtx{
					ScenePlayer: scenePlayer,
					ActionType:  t,
					CharacterId: id,
				}, scenePlayer.channelInfo.serverSceneSync)
			}
		}
	}
}
