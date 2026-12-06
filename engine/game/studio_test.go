package game

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"gucooing/lolo/config"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/pkg/ofnet"
	"gucooing/lolo/protocol/proto"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type studioWire struct {
	ofnet.Conn
	packets int
}

func (w *studioWire) SendBin(packet, cmd uint32, body []byte) { w.packets++ }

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
		sp := &ScenePlayer{Player: p, CurScene: &model.ScenePlayerInfo{Player: p, Pos: &proto.Vector3{X: 120}}, channelInfo: c}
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
	if w1.packets != 2 || w2.packets != 2 || w3.packets != 0 {
		t.Fatal("channel isolation", w1.packets, w2.packets, w3.packets)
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
	a.studioSnapshot(scene.GardenFurnitureInfoMap)
	if len(scene.GardenFurnitureInfoMap) != 3 || len(a.studioList()) != 3 || len(a.sceneGardenData.GardenFurnitureInfoMap) != 0 {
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
}
