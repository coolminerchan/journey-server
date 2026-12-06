package game

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/gin-gonic/gin"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/config"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/pkg/ofnet"
	"gucooing/lolo/protocol/cmd"
	"gucooing/lolo/protocol/proto"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type studioWire struct {
	ofnet.Conn
	packets int
	batches []*proto.GardenFurnitureBatchUpdateNotice
	scenes  []*proto.SceneData
	removed []int64
}

func (w *studioWire) SendBin(packet, cmdID uint32, body []byte) {
	w.packets++
	if cmdID == cmd.Get().GetCmdIdByProtoObj(new(proto.SceneGardenFurnitureRemoveNotice)) {
		var remove proto.SceneGardenFurnitureRemoveNotice
		if err := pb.Unmarshal(body, &remove); err != nil {
			panic(err)
		}
		w.removed = append(w.removed, remove.FurnitureId)
	}
}

func (w *studioWire) Send(packet uint32, msg pb.Message) {
	w.packets++
	wire, err := pb.Marshal(msg)
	if err != nil {
		panic(err)
	}
	copy := msg.ProtoReflect().Type().New().Interface()
	if err = pb.Unmarshal(wire, copy); err != nil {
		panic(err)
	}
	switch m := copy.(type) {
	case *proto.GardenFurnitureBatchUpdateNotice:
		w.batches = append(w.batches, m)
	case *proto.SceneDataNotice:
		w.scenes = append(w.scenes, m.Data)
	}
}

func TestStudioPlayers(t *testing.T) {
	root := os.Getenv("OVERFIELD_LIFE_COMPONENT")
	if root == "" {
		t.Skip("needs the game resource directory")
	}
	config.SetDefaultConfig()
	config.GetResources().ResourcePath = filepath.Join(root, "Resource")
	config.GetResources().DataPath = filepath.Join(root, "data")
	log.NewApp()
	log.NewGame()
	gdconf.LoadGameConfig()
	for id := range studioModelIDs {
		if gdconf.GetHomeItemConfigure(id).GetItemID() != int32(id) {
			t.Fatalf("unusable catalog item %d", id)
		}
	}
	g := &Game{gateTaskChan: make(chan GateTask), doneChan: make(chan struct{}), userMap: map[uint32]*model.Player{}}
	room := func(id uint32) *ChannelInfo {
		return &ChannelInfo{SceneInfo: &SceneInfo{SceneId: 1}, ChannelId: id, ChannelLabel: id, allPlayer: map[uint32]*ScenePlayer{}, sceneGardenData: &model.SceneGardenData{}}
	}
	a, other := room(1), room(2)
	player := func(id uint32, c *ChannelInfo) (*model.Player, *studioWire) {
		wire := new(studioWire)
		p := &model.Player{Online: true, LoginUUID: "test", Conn: wire}
		p.UserId = id
		g.userMap[id] = p
		sp := &ScenePlayer{Player: p, CurScene: &model.ScenePlayerInfo{Player: p, Team: &model.TeamInfo{}, Pos: &proto.Vector3{X: 120}}, channelInfo: c}
		c.allPlayer[id] = sp
		g.getWordInfo().allScenePlayer.Store(id, sp)
		return p, wire
	}
	p, w1 := player(11, a)
	friend, w2 := player(12, a)
	_, w3 := player(13, other)
	token := bytes.Repeat([]byte{9}, 32)
	hash := sha256.Sum256(token)
	tag := base64.RawURLEncoding.EncodeToString(hash[:16])
	if _, ok := g.studioPair(p, "/studio "+tag); !ok {
		t.Fatal("ordinary player pairing")
	}
	if _, ok := g.studioPair(friend, "/studio "+tag); ok {
		t.Fatal("pairing reassigned")
	}
	router := gin.New()
	router.POST("/dispatch/studio/v1", g.studioHTTP)
	api := func(secret, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/dispatch/studio/v1", bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+secret)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, r)
		return res
	}
	go func() {
		for {
			select {
			case job := <-g.gateTaskChan:
				g.gateTask(job)
			case <-g.doneChan:
				return
			}
		}
	}()
	defer close(g.doneChan)
	res := api(base64.RawURLEncoding.EncodeToString(token), "{\"op\":\"read\"}")
	var state struct {
		Context  uint64
		Position []int32
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &state) != nil || state.Context == 0 || state.Position[0] != 120 {
		t.Fatal(res.Code, res.Body.String())
	}
	if api(tag, "{}").Code != 401 {
		t.Fatal("digest was accepted as credential")
	}
	one := []studioProp{{Key: 1, Item: 5040001, X: 120}, {Key: 2, Item: 5040002, Z: 300}}
	if err := a.replaceStudio(p.UserId, 0, one); err != nil {
		t.Fatal(err)
	}
	if w1.packets != 1 || w2.packets != 1 || w3.packets != 0 {
		t.Fatal("channel isolation", w1.packets, w2.packets, w3.packets)
	}
	if len(w1.batches) != 1 || w1.batches[0].PlayerId != 0 || len(w1.batches[0].NewFurnitureList) != 2 {
		t.Fatal("a live viewer needs the stock model-creating batch")
	}
	if err := a.replaceStudio(friend.UserId, 0, one[:1]); err != nil {
		t.Fatal(err)
	}
	if err := a.replaceStudio(p.UserId, 1, append(one, studioProp{Key: 3, Item: 1})); err == nil || a.studio.count() != 3 {
		t.Fatal("partial write")
	}
	if err := a.replaceStudio(p.UserId, 1, one); err != nil || a.studio[p.UserId].rev != 1 {
		t.Fatal("idempotence")
	}
	scene := a.sceneGardenData.SceneGardenData()
	a.studioSnapshot(scene.OtherPlayerFurnitureInfoMap)
	if len(scene.OtherPlayerFurnitureInfoMap) != 3 || len(a.studioList()) != 3 || len(scene.GardenFurnitureInfoMap) != 0 || len(a.sceneGardenData.OtherPlayerFurnitureInfoMap) != 0 {
		t.Fatal("late join or inventory isolation")
	}
	if _, err := g.studioCommand(tag, g.studio.byTag[tag], p, studioRequest{Op: "clear", Context: state.Context + 1, Revision: 1}); err == nil {
		t.Fatal("stale room")
	}
	if _, err := g.studioCommand(tag, g.studio.byTag[tag], p, studioRequest{Op: "clear", Context: state.Context, Revision: 1}); err != nil || a.studio.count() != 1 {
		t.Fatal(err, "clear owner")
	}
	a.dropStudio(friend.UserId)
	if a.studio.count() != 0 {
		t.Fatal("leave")
	}
	g.studio.logout(p)
	if api(base64.RawURLEncoding.EncodeToString(token), "{\"op\":\"read\"}").Code != 401 {
		t.Fatal("logout")
	}
	t.Run("forty blocks in plaza 1314", func(t *testing.T) {
		if err := db.NewDB(&db.Option{Type: db.Sqlite, Dsn: filepath.Join(t.TempDir(), "scene.db"), MaxOpenConns: 1, MaxIdleConns: 1}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		for _, uid := range []uint32{100, 101, 102} {
			if _, err := db.GetGameBasicOrCreate(uid); err != nil {
				t.Fatal(err)
			}
		}
		g.worldTask = model.NewWorldTask()
		prev := model.OneSTickCount
		model.OneSTickCount = 20
		t.Cleanup(func() { model.OneSTickCount = prev })
		c := room(1314)
		c.game = g
		c.SceneInfo.SceneId = 9999
		owner, w := player(100, c)
		viewer, witness := player(101, c)
		sp := c.allPlayer[viewer.UserId]
		sp.studioHolding = true
		var circle []studioProp
		for i := 0; i < 40; i++ {
			angle := float64(i) * 2 * math.Pi / 40
			circle = append(circle, studioProp{Key: uint32(i + 1), Item: 5040061, X: int32(800 + math.Round(500*math.Cos(angle))), Y: 125, Z: int32(-400 + math.Round(500*math.Sin(angle)))})
		}
		replace := func(rev uint64, props []studioProp) {
			t.Helper()
			if err := c.replaceStudio(owner.UserId, rev, props); err != nil {
				t.Fatal(err)
			}
		}
		replace(0, circle[:32])
		if _, ok := g.studioPair(owner, "/studio "+tag); !ok {
			t.Fatal("pair plaza actor")
		}
		secret := base64.RawURLEncoding.EncodeToString(token)
		read := api(secret, "{\"op\":\"read\"}")
		var scene struct {
			Context      uint64
			Scene, Label int
		}
		if read.Code != 200 || json.Unmarshal(read.Body.Bytes(), &scene) != nil || scene.Scene != 9999 || scene.Label != 1314 {
			t.Fatal("read current channel", read.Body.String())
		}
		request, err := json.Marshal(studioRequest{Op: "apply", Context: scene.Context, Revision: 1, Props: circle})
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(160 * time.Millisecond)
		response := api(secret, string(request))
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
		if len(w.batches) != 2 || len(w.batches[1].NewFurnitureList) != 40 || len(witness.batches) != 0 || w3.packets != 0 {
			t.Fatal("channel delivery or carry guard")
		}
		sp.studioHolding = false
		c.flushStudioModels()
		if len(witness.batches) != 1 || c.studioRenderPending {
			t.Fatal("deferred final revision")
		}
		rendered := w.batches[1]
		ids := map[int64]bool{}
		for _, row := range rendered.NewFurnitureList {
			dist := math.Hypot(float64(row.Pos.X-800), float64(row.Pos.Z+400))
			if row.FurnitureItemId != 5040061 || row.Pos.Y != 125 || math.Abs(dist-500) > 1 || row.FurnitureId == 0 || ids[row.FurnitureId] {
				t.Fatal("circle geometry", row)
			}
			ids[row.FurnitureId] = true
		}
		for _, row := range witness.batches[0].NewFurnitureList {
			if !ids[row.FurnitureId] {
				t.Fatal("viewer instance mismatch")
			}
		}
		if len(witness.batches[0].NewFurnitureList) != 40 || rendered.PlayerId != 0 {
			t.Fatal("incomplete view")
		}
		replace(2, circle)
		if len(w.batches) != 2 || c.studio[owner.UserId].rev != 2 {
			t.Fatal("duplicate apply redrew scene")
		}
		_, late := player(102, c)
		c.SceneDataNotice(c.allPlayer[102])
		if len(late.scenes) != 1 || len(late.scenes[0].Players) != 3 || len(late.scenes[0].SceneGardenData.OtherPlayerFurnitureInfoMap) != 40 {
			t.Fatal("late join")
		}
		for id, row := range late.scenes[0].SceneGardenData.OtherPlayerFurnitureInfoMap {
			if !ids[id] || row.PlayerId != 0 {
				t.Fatal("late ownership")
			}
		}
		c.sceneGardenData.GardenFurnitureInfoMap = map[int64]*model.FurnitureDetailsInfo{11: {FurnitureId: 11, FurnitureItemId: 5040001}}
		c.sceneGardenData.OtherPlayerFurnitureInfoMap = map[uint32]*model.FurnitureDetailsInfo{101: {FurnitureId: 22, FurnitureItemId: 5040002}}
		old := c.studio[owner.UserId].objects[circle[0].Key].info.FurnitureId
		circle[0].X++
		replace(2, circle)
		if len(w.scenes) != 1 || len(w.batches) != 2 || len(w.removed) != 1 || w.removed[0] != old {
			t.Fatal("mixed-layout refresh")
		}
		garden := w.scenes[0].SceneGardenData
		if len(garden.GardenFurnitureInfoMap) != 1 || len(garden.OtherPlayerFurnitureInfoMap) != 41 || garden.OtherPlayerFurnitureInfoMap[22].PlayerId != 101 || garden.OtherPlayerFurnitureInfoMap[old] != nil {
			t.Fatal("lost ownership or retained old instance")
		}
		replace(3, nil)
		if len(w.removed) != 41 || len(c.sceneGardenData.GardenFurnitureInfoMap) != 1 || len(c.sceneGardenData.OtherPlayerFurnitureInfoMap) != 1 || c.studio.count() != 0 {
			t.Fatal("clear left ghost or changed permanent garden")
		}
	})
}
