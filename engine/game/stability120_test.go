package game

import (
	"encoding/json"
	"google.golang.org/protobuf/proto"
	"gucooing/lolo/config"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/cmd"
	pb "gucooing/lolo/protocol/proto"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAuditGachaSnapshot(t *testing.T) {
	root := os.Getenv("OVERFIELD_LIFE_COMPONENT")
	if root == "" {
		t.Skip("need clean component")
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
	user, err := db.CreateOFUser(&db.OFUser{UserId: 2100022, SdkUid: 110022})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.GetOFGameByUserId(user.UserId); err != nil {
		t.Fatal(err)
	}
	if _, err = db.GetGameBasicOrCreate(user.UserId); err != nil {
		t.Fatal(err)
	}
	p := &model.Player{UserId: user.UserId}
	wire := &wardrobeTestWire{replies: map[uint32]proto.Message{}}
	p.Init(wire, "test")
	game := &Game{userMap: map[uint32]*model.Player{p.UserId: p}}
	game.newRouter()
	pool := gdconf.GetGachaData(1000).Conf
	costID := uint32(pool.ConsumeItem2ID)
	if pool.Method2Count != 10 || pool.ConsumeItem2Num < 1 {
		t.Fatal("unexpected fixture")
	}
	p.GetItemModel().AddItemBase(costID, 1000)
	if err := p.SavePlayerAndWait(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if game.ensureDailyQuestActivation(p, now, true) != 1 || game.ensureRandomTaskActivation(p, now, true) != 1 {
		t.Fatal("task setup failed")
	}
	msg := &alg.GameMsg{PacketHead: &pb.PacketHead{PacketId: 11, MsgId: cmd.GachaReq}, Body: &pb.GachaReq{GachaId: 1000, IsSingle: false}}
	game.routeHandle(wire, p.UserId, p.LoginUUID, msg)
	result, ok := wire.replies[11].(*pb.GachaRsp)
	if !ok || result.Status != 1 {
		t.Fatalf("gacha rsp=%T, status=%v", wire.replies[11], result.GetStatus())
	}
	read := func() *model.Player {
		raw, e := db.ReadOFGameBin(user.UserId)
		if e != nil {
			t.Fatal(e)
		}
		var x model.Player
		if e = json.Unmarshal(raw, &x); e != nil {
			t.Fatal(e)
		}
		return &x
	}
	before := read()
	count := func(x *model.Player) uint64 { return x.AchievementCount(60010071) }
	bal := func(x *model.Player) int64 { return x.GetItemModel().GetItemBaseInfo(costID).Num }
	game.routeHandle(wire, p.UserId, p.LoginUUID, msg)
	if err := p.SavePlayerAndWait(); err != nil {
		t.Fatal(err)
	}
	after := read()
	t.Logf("10 draws, immediate SQL spend=%d; achievement 60010071: memory=%d immediate SQL=%d after separate save=%d; replay extra cost=%d", 1000-bal(before), count(p), count(before), count(after), bal(before)-bal(after))
	if count(p) != count(before) {
		t.Error("successful draw and achievement have different durability")
	}
	t.Run("PlainMail", func(t *testing.T) {
		for i, id := range []string{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"} {
			content := db.BroadcastContent{Sender: "Test", Title: "Plain", Content: "Text", Days: 1}
			if i == 1 {
				content.Title = "Gift"
				content.Awards = []db.MailAward{{ItemID: 108, Num: 1}}
			}
			preview, e := db.PreviewBroadcastMail(content)
			if e != nil {
				t.Fatal(e)
			}
			if _, _, _, e := db.SendBroadcastMail(id, content, preview.AudienceSHA, now); e != nil {
				t.Fatal(e)
			}
		}
		game.OperateMails(p, &alg.GameMsg{PacketHead: &pb.PacketHead{PacketId: 12}, Body: &pb.OperateMailsReq{OperateType: pb.MailOperateType_MailOperateType_ClaimAll}})
		resp, ok := wire.replies[12].(*pb.OperateMailsRsp)
		if !ok || resp.Status != 1 {
			t.Fatalf("unexpected reply %v", resp.GetStatus())
		}
		rows, e := db.GetPlayerMails(p.UserId, now)
		if e != nil {
			t.Fatal(e)
		}
		var found bool
		for _, row := range rows {
			if row.Title == "Plain" {
				found = true
				t.Logf("after ClaimAll: plain message read=%v claimed=%v; rewards=%d", row.Readed, row.Claimed, len(resp.ClaimResult))
				game.OperateMails(p, &alg.GameMsg{PacketHead: &pb.PacketHead{PacketId: 13}, Body: &pb.OperateMailsReq{OperateType: pb.MailOperateType_MailOperateType_DeleteAllReaded}})
				removed := wire.replies[13].(*pb.OperateMailsRsp)
				for _, id := range removed.DeletedMailIds {
					if id == row.ID {
						t.Error("unopened text-only notice removed by DeleteAllReaded after ClaimAll")
					}
				}
				if row.Readed || row.Claimed {
					t.Error("plain message state changed without an attachment")
				}
			}
		}
		if !found {
			t.Fatal("missing notice")
		}
	})
}
