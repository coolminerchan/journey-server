package game

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Authentication starts in ordinary, authenticated player chat. Only the
// digest is pasted into chat. The separate tool keeps the actual random token.
type studioIdentity struct {
	uid      uint32
	login    string
	member   *ScenePlayer
	context  uint64
	last     time.Time
	lastEdit time.Time
}
type studioSessions struct {
	sync.Mutex
	byTag    map[string]*studioIdentity
	byPlayer map[uint32]string
	next     uint64
}

func (g *Game) studioPair(p *model.Player, text string) (bool, bool) {
	if !strings.HasPrefix(text, "/studio ") {
		return false, false
	}
	tag := strings.TrimSpace(strings.TrimPrefix(text, "/studio "))
	return true, g.studio.bind(p, tag)
}

func (ss *studioSessions) bind(p *model.Player, tag string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(tag)
	if err != nil || len(raw) != 16 || base64.RawURLEncoding.EncodeToString(raw) != tag || !p.Online {
		return false
	}
	ss.Lock()
	defer ss.Unlock()
	if ss.byTag == nil {
		ss.byTag = make(map[string]*studioIdentity)
		ss.byPlayer = make(map[uint32]string)
	}
	if old := ss.byTag[tag]; old != nil && old.uid != p.UserId {
		return false
	}
	delete(ss.byTag, ss.byPlayer[p.UserId])
	ss.byTag[tag] = &studioIdentity{uid: p.UserId, login: p.LoginUUID}
	ss.byPlayer[p.UserId] = tag
	return true
}
func (ss *studioSessions) logout(p *model.Player) {
	ss.Lock()
	defer ss.Unlock()
	key := ss.byPlayer[p.UserId]
	if v := ss.byTag[key]; v != nil && v.login == p.LoginUUID {
		delete(ss.byTag, key)
		delete(ss.byPlayer, p.UserId)
	}
}

type studioProp struct {
	Key  uint32 `json:"key"`
	Item uint32 `json:"item"`
	X    int32  `json:"x"`
	Y    int32  `json:"y"`
	Z    int32  `json:"z"`
	Yaw  int32  `json:"yaw"`
}
type studioRequest struct {
	Crew     *crewRequest `json:"crew,omitempty"`
	Op       string       `json:"op"`
	Context  uint64       `json:"context"`
	Revision uint64       `json:"revision"`
	Props    []studioProp `json:"props,omitempty"`
}
type studioObject struct {
	data studioProp
	info *proto.FurnitureDetailsInfo
}
type studioSet struct {
	rev     uint64
	objects map[uint32]studioObject
}
type studioRoom map[uint32]*studioSet // game loop; transient and separate from inventory and home layouts
func (r studioRoom) count() int {
	n := 0
	for _, s := range r {
		n += len(s.objects)
	}
	return n
}

// Studio furniture has no inventory owner. The scene initializer reads the
// per-instance owner from this map, unlike the permanent garden layout.
func (c *ChannelInfo) studioSnapshot(target map[int64]*proto.SceneGardenOtherPlayerData) {
	for _, s := range c.studio {
		for _, o := range s.objects {
			target[o.info.FurnitureId] = &proto.SceneGardenOtherPlayerData{FurnitureInfo: o.info}
		}
	}
}
func (c *ChannelInfo) studioList() []*proto.FurnitureDetailsInfo {
	list := c.sceneGardenData.NewFurnitureList()
	for _, s := range c.studio {
		for _, o := range s.objects {
			list = append(list, o.info)
		}
	}
	return list
}

// The stock game creates placed models from the complete furniture batch or
// the scene snapshot. Its single-furniture update does not create a model.
// A batch attributes every entry to one player and replaces all settled
// objects. Use the normal per-viewer scene data when other ownership exists.
func (c *ChannelInfo) refreshStudioModels() {
	if len(c.allPlayer) == 0 {
		return
	}
	c.studioRenderPending = true
	for _, member := range c.allPlayer {
		member.studioRefreshPending = true
	}
	c.flushStudioModels()
}

func (c *ChannelInfo) flushStudioModels() {
	if !c.studioRenderPending {
		return
	}
	c.studioRenderPending = false
	mixed := len(c.sceneGardenData.GardenFurnitureInfoMap) != 0 ||
		len(c.sceneGardenData.OtherPlayerFurnitureInfoMap) != 0 || c.publicFurnitureState.hasPlacements()
	var batch *proto.GardenFurnitureBatchUpdateNotice
	for _, member := range c.allPlayer {
		if !member.studioRefreshPending {
			continue
		}
		if member.NetFreeze || member.Player.NetFreeze || c.chaiInfoMap[member.UserId] != nil ||
			member.studioHolding || c.publicFurnitureState.isHolding(member) {
			c.studioRenderPending = true
			continue
		}
		if mixed {
			c.SceneDataNotice(member)
			if c.channelType == model.ChannelTypePublic {
				c.syncPublicHands(member)
			}
		} else {
			if batch == nil {
				batch = c.gardenFurnitureSnapshot(0)
			}
			c.sendPlayer(member, 0, batch)
		}
		member.studioRefreshPending = false
	}
}
func (c *ChannelInfo) dropStudio(uid uint32) {
	c.exitCrew(uid)
	if saved := c.studio[uid]; saved != nil {
		delete(c.studio, uid)
		for _, o := range saved.objects {
			c.releaseFurnitureSeats(o.info.FurnitureId)
			c.notifyPublicFurnitureRemoved(o.info)
		}
	}
}

func (c *ChannelInfo) replaceStudio(uid uint32, revision uint64, props []studioProp) error {
	if len(props) > 256 {
		return errors.New("每位玩家每个片场最多 256 件")
	}
	prior := c.studio[uid]
	if prior == nil {
		prior = &studioSet{}
	}
	if prior.rev != revision {
		return errors.New("布景已变化，请重新读取现场")
	}
	if c.studio.count()-len(prior.objects)+len(props) > 1024 {
		return errors.New("这个频道暂时没有足够的布景容量")
	}
	next := make(map[uint32]studioObject, len(props))
	for _, p := range props {
		if _, used := next[p.Key]; used || p.Key == 0 || !studioModelIDs[p.Item] || gdconf.GetHomeItemConfigure(p.Item).GetItemID() != int32(p.Item) || p.X < -10000000 || p.X > 10000000 || p.Y < -10000000 || p.Y > 10000000 || p.Z < -10000000 || p.Z > 10000000 || p.Yaw < -36000 || p.Yaw > 36000 {
			return errors.New("家具、坐标或布景编号无效")
		}
		if prev, ok := prior.objects[p.Key]; ok && prev.data == p {
			next[p.Key] = prev
			continue
		}
		// A changed model or transform uses a fresh instance so existing clients
		// drop its old seats and reconstruct exactly once.
		next[p.Key] = studioObject{p, &proto.FurnitureDetailsInfo{FurnitureId: model.NextFurnitureId(), FurnitureItemId: p.Item, Pos: &proto.Vector3{X: p.X, Y: p.Y, Z: p.Z}, Rotation: &proto.Vector3{Y: p.Yaw}}}
	}
	if c.studio == nil {
		c.studio = make(studioRoom)
	}
	changed := false
	rebuild := false
	for k, o := range prior.objects {
		if next[k].info != o.info {
			changed = true
			c.releaseFurnitureSeats(o.info.FurnitureId)
			c.notifyPublicFurnitureRemoved(o.info)
		}
	}
	for k, o := range next {
		if prior.objects[k].info != o.info {
			changed = true
			rebuild = true
		}
	}
	if changed {
		if team := c.crewOf(uid); team != nil {
			if grant := team.Grants[uid]; grant != nil {
				for _, key := range grant.Keys {
					old, okOld := prior.objects[key]
					newRow, okNew := next[key]
					if !okOld || !okNew || old.data.Item != newRow.data.Item {
						delete(team.Grants, uid)
						break
					}
				}
			}
		}
		c.studio[uid] = &studioSet{prior.rev + 1, next}
		if rebuild {
			c.refreshStudioModels()
		}
	}
	return nil
}

func (g *Game) studioHTTP(ctx *gin.Context) {
	g.pairedHTTP(ctx, &g.studio)
}

func (g *Game) beachHTTP(ctx *gin.Context) {
	g.pairedHTTP(ctx, &g.beachPairs)
}

func (g *Game) pairedHTTP(ctx *gin.Context, ss *studioSessions) {
	ctx.Header("Cache-Control", "no-store")
	token, ok := strings.CutPrefix(ctx.GetHeader("Authorization"), "Bearer ")
	key, err := base64.RawURLEncoding.DecodeString(token)
	if !ok || err != nil || len(key) != 32 {
		ctx.AbortWithStatusJSON(401, gin.H{"error": "请先在游戏内配对摄影棚"})
		return
	}
	digest := sha256.Sum256(key)
	tag := base64.RawURLEncoding.EncodeToString(digest[:16])
	ss.Lock()
	binding := ss.byTag[tag]
	if binding == nil {
		ss.Unlock()
		ctx.AbortWithStatusJSON(401, gin.H{"error": "配对未生效，请在游戏聊天发送本机配对指令"})
		return
	}
	if time.Since(binding.last) < 150*time.Millisecond {
		ss.Unlock()
		ctx.AbortWithStatusJSON(429, gin.H{"error": "操作太快，请稍后重试"})
		return
	}
	binding.last = time.Now()
	ss.Unlock()
	var q studioRequest
	isBeach := ss == &g.beachPairs
	limit := int64(32768)
	if isBeach {
		limit = 256
	}
	dec := json.NewDecoder(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, limit))
	dec.DisallowUnknownFields()
	if isBeach {
		var command struct {
			Op string `json:"op"`
		}
		if dec.Decode(&command) != nil || dec.Decode(new(any)) != io.EOF || len(command.Op) == 0 || len(command.Op) > 100 {
			ctx.AbortWithStatusJSON(400, gin.H{"error": "大屏请求格式有误"})
			return
		}
		q.Op = command.Op
	} else if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || (q.Op != "read" && q.Op != "apply" && q.Op != "clear" && q.Op != "crew") || (q.Crew != nil) != (q.Op == "crew") || q.Op != "apply" && len(q.Props) > 0 || q.Op == "apply" && q.Props == nil {
		ctx.AbortWithStatusJSON(400, gin.H{"error": "片场请求格式有误"})
		return
	}
	requestCtx := ctx.Request.Context()
	reply := make(chan funcTaskResult, 1)
	job := &FuncTask{UserId: binding.uid, reply: reply, Fn: func(p *model.Player) (any, error) {
		if requestCtx.Err() != nil {
			return nil, requestCtx.Err()
		}
		if isBeach {
			ss.Lock()
			bound := ss.byTag[tag] == binding
			ss.Unlock()
			if !bound || !p.Online || p.LoginUUID != binding.login {
				return nil, errors.New("登录已结束")
			}
			return json.RawMessage(g.beachScreenReply(p, beachPrefix+q.Op)), nil
		}
		return g.studioCommand(tag, binding, p, q)
	}}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case g.gateTaskChan <- job:
	case <-g.doneChan:
		ctx.AbortWithStatus(503)
		return
	case <-timer.C:
		ctx.AbortWithStatus(503)
		return
	case <-requestCtx.Done():
		return
	}
	select {
	case res := <-reply:
		if res.err != nil {
			ctx.JSON(409, gin.H{"error": res.err.Error()})
		} else {
			ctx.JSON(200, res.msg)
		}
	case <-g.doneChan:
		ctx.AbortWithStatus(503)
	case <-requestCtx.Done():
	case <-timer.C:
		ctx.AbortWithStatus(504)
	}
}
func (g *Game) studioCommand(tag string, b *studioIdentity, p *model.Player, q studioRequest) (any, error) {
	ss := &g.studio
	ss.Lock()
	current := ss.byTag[tag]
	ss.Unlock()
	if current != b || !p.Online || p.NetFreeze || p.LoginUUID != b.login {
		return nil, errors.New("当前登录已结束，请重新配对")
	}
	sp := g.getWordInfo().getScenePlayer(p)
	if sp == nil || sp.Player != p || sp.CurScene == nil || sp.channelInfo == nil || sp.channelInfo.SceneInfo == nil || sp.channelInfo.allPlayer[p.UserId] != sp {
		return nil, errors.New("请先进入一个地图频道")
	}
	pos := sp.CurScene.GetPos()
	if pos == nil {
		return nil, errors.New("等待游戏同步人物位置，请稍后读取现场")
	}
	c := sp.channelInfo
	if b.member != sp || b.context == 0 || sp.studioVisit == 0 {
		ss.next++
		sp.studioVisit = ss.next
		b.context = ss.next
		b.member = sp
	}
	var crew any
	if q.Op == "crew" {
		if q.Context != sp.studioVisit {
			return nil, errors.New("请重新读取当前频道")
		}
		var err error
		crew, err = c.crewCommand(p.UserId, q.Crew, time.Now())
		if err != nil {
			return nil, err
		}
	} else if q.Op != "read" {
		if q.Context != sp.studioVisit {
			return nil, errors.New("频道已切换，请重新读取现场")
		}
		if time.Since(b.lastEdit) < time.Second {
			return nil, errors.New("布景刚刚更新，请稍候一秒")
		}
		if err := c.crewLockError(p.UserId, q.Props, time.Now().UnixMilli()); err != nil {
			return nil, err
		}
		if err := c.replaceStudio(p.UserId, q.Revision, q.Props); err != nil {
			return nil, err
		}
		b.lastEdit = time.Now()
	}
	scale := 1.0
	if d := pos.GetDecimalPlaces(); d != 0 && d <= 9 {
		scale = 100 / math.Pow10(int(d))
	}
	rows := []studioProp{}
	var rev uint64
	if set := c.studio[p.UserId]; set != nil {
		rev = set.rev
		for _, v := range set.objects {
			rows = append(rows, v.data)
		}
		slices.SortFunc(rows, func(a, b studioProp) int {
			if a.Key < b.Key {
				return -1
			}
			if a.Key > b.Key {
				return 1
			}
			return 0
		})
	}
	return gin.H{"crew": crew, "used": c.studio.count(), "limit": 1024, "context": sp.studioVisit, "scene": c.SceneInfo.SceneId, "channel": c.ChannelId, "label": c.ChannelLabel, "revision": rev, "props": rows, "position": []int32{int32(math.Round(float64(pos.X) * scale)), int32(math.Round(float64(pos.Y) * scale)), int32(math.Round(float64(pos.Z) * scale))}}, nil
}
