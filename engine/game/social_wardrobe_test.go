package game

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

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

type wardrobeTestWire struct {
	ofnet.Conn
	replies map[uint32]pb.Message
}

func (w *wardrobeTestWire) Send(id uint32, m pb.Message) { w.replies[id] = pb.Clone(m) }
func (w *wardrobeTestWire) GetSeqId() uint32             { return 1 }

func TestOfflineFriendAndAccessoryRequests(t *testing.T) {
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
	if err := db.NewDB(&db.Option{Type: db.Sqlite, Dsn: filepath.Join(t.TempDir(), "test.db"), MaxOpenConns: 1, MaxIdleConns: 1, PersistShardNum: 1, PersistBufSize: 16}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.StopPersist(); db.Close() })
	g := &Game{}
	w := &wardrobeTestWire{replies: map[uint32]pb.Message{}}
	p := &model.Player{UserId: 2100011}
	p.Init(w, "test")
	msg := func(packet uint32, body pb.Message) *alg.GameMsg {
		return &alg.GameMsg{PacketHead: &proto.PacketHead{PacketId: packet}, Body: body}
	}
	call := func(t *testing.T, handler func(*model.Player, *alg.GameMsg), event *alg.GameMsg, want proto.StatusCode) {
		t.Helper()
		handler(p, event)
		if got := w.replies[event.PacketId].(rewardResponse).GetStatus(); got != want {
			t.Fatalf("%T: got %v, want %v", event.Body, got, want)
		}
	}
	t.Run("offline-application", func(t *testing.T) {
		const other uint32 = 2100012
		for _, id := range []uint32{p.UserId, other} {
			if _, err := db.GetGameBasicOrCreate(id); err != nil {
				t.Fatal(err)
			}
		}
		add := &proto.FriendAddReq{PlayerId: other}
		call(t, g.FriendAdd, msg(1, add), 1)
		rows, err := db.GetAllFriendApply(other)
		if err != nil || len(rows) != 1 || rows[0].UserId != p.UserId {
			t.Fatalf("offline inbox: %v", err)
		}
		call(t, g.FriendAdd, msg(2, add), proto.StatusCode_StatusCode_FriendApplyExist)
		if err := db.FriendHandleApply(other, p.UserId, true); err != nil {
			t.Fatal(err)
		}
		call(t, g.FriendAdd, msg(3, add), proto.StatusCode_StatusCode_FriendExist)
		if err := db.CreateFriendBlack(other, p.UserId, true); err != nil {
			t.Fatal(err)
		}
		call(t, g.FriendAdd, msg(4, add), proto.StatusCode_StatusCode_FriendBlack)
		call(t, g.FriendAdd, msg(5, &proto.FriendAddReq{PlayerId: 4433221}), proto.StatusCode_StatusCode_FriendNotExist)
		const third uint32 = 2100013
		if _, err := db.GetGameBasicOrCreate(third); err != nil {
			t.Fatal(err)
		}
		status, _, err := db.ApplyFriend(third, p.UserId)
		if err != nil || status != 1 {
			t.Fatalf("reverse application: %v %v", status, err)
		}
		call(t, g.FriendAdd, msg(6, &proto.FriendAddReq{PlayerId: third}), 1)
		for _, pair := range [][2]uint32{{p.UserId, third}, {third, p.UserId}} {
			n, e := db.GetIsFiend(pair[0], pair[1])
			if e != nil || n != 1 {
				t.Fatal("missing reciprocal friendship", pair, e)
			}
		}

	})
	const wing uint32 = 4201064
	p.GetItemModel().AddItemFashion(wing)
	p.GetItemModel().AddItemBase(102, 100)
	p.GetItemModel().AddItemBase(401, 3)
	p.GetItemModel().AddItemBase(402, 3)
	arg := func(kind uint32) *proto.GenericGameAReq {
		return &proto.GenericGameAReq{GenericMsgId: kind, Params: []*proto.CommonParam{{IntValue: int64(wing)}}}
	}
	choose := func(id uint32) *proto.OutfitColorantSelectReq {
		return &proto.OutfitColorantSelectReq{OutfitId: wing, ColorantItemId: id}
	}
	t.Run("paid-wing-fixed-dye", func(t *testing.T) {
		call(t, g.GenericGameA, msg(10, arg(5)), 1)
		call(t, g.OutfitColorantSelect, msg(11, choose(402)), 1)
		call(t, g.GenericGameA, msg(14, arg(7)), proto.StatusCode_StatusCode_RandomDyeStuffNotRandomColor)
		call(t, g.OutfitDye, msg(15, &proto.OutfitDyeReq{OutfitId: wing, SchemeIndex: 1, AddRateColorIndex: 2}), proto.StatusCode_StatusCode_BadReq)
		call(t, g.OutfitDye, msg(16, &proto.OutfitDyeReq{OutfitId: wing, SchemeIndex: 2, AddRateColorIndex: 1}), proto.StatusCode_StatusCode_OutfitSchemeIndexNotUnlock)

		dye := msg(12, &proto.OutfitDyeReq{OutfitId: wing, SchemeIndex: 1, Pos: 0, AddRateColorIndex: 1})
		call(t, g.OutfitDye, dye, 1)
		call(t, g.OutfitDye, dye, 1)
		call(t, g.OutFitDyeSave, msg(13, &proto.OutFitDyeSaveReq{OutfitId: wing, SchemeIndex: 1, Pos: 0, IsSaveDyeResult: true}), 1)
		raw, e := db.ReadOFGameBin(p.UserId)
		if e != nil {
			t.Fatal(e)
		}
		var saved model.Player
		if e = json.Unmarshal(raw, &saved); e != nil {
			t.Fatal(e)
		}
		slot := saved.OwnedDyeOutfit(wing).GetDyeScheme(1)
		if !slot.GetUnlocked() || len(slot.Colors) != 1 || slot.Colors[0].Red != 255 || saved.Item.GetItemBaseInfo(402).Num != 2 || saved.Item.GetItemBaseInfo(102).Num != 0 {
			t.Fatal("incorrect saved wing, dye stock or payment")
		}
	})
	t.Run("refresh-random-palette", func(t *testing.T) {
		call(t, g.OutfitColorantSelect, msg(20, choose(401)), 1)
		first := p.Wardrobe.Picture
		refresh := msg(21, arg(7))
		call(t, g.GenericGameA, refresh, 1)
		call(t, g.OutfitColorantSelect, msg(22, choose(401)), 1)
		next := w.replies[22].(*proto.OutfitColorantSelectRsp).GetParam().GetPictureId()
		if first == next || next < 1 || next > 4 {
			t.Fatalf("palette stayed %d -> %d", first, next)
		}
		call(t, g.GenericGameA, refresh, 1)
		raw, e := db.ReadOFGameBin(p.UserId)
		if e != nil {
			t.Fatal(e)
		}
		var reloaded model.Player
		if e = json.Unmarshal(raw, &reloaded); e != nil || reloaded.Wardrobe == nil || reloaded.Wardrobe.Picture != next {
			t.Fatal("refreshed palette did not persist", e)
		}
		wrong := arg(7)
		wrong.Params[0].IntValue++
		call(t, g.GenericGameA, msg(23, wrong), proto.StatusCode_StatusCode_NotDye)
		if p.Wardrobe.Picture != next || p.Item.GetItemBaseInfo(401).Num != 3 {
			t.Fatal("refresh replay or cost")
		}
	})
}
