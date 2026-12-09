package game

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"gucooing/lolo/config"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	pb "gucooing/lolo/protocol/proto"
)

func TestWelcomeBadgeMailClaim(t *testing.T) {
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
	if err := db.NewDB(&db.Option{Type: db.Sqlite, Dsn: filepath.Join(t.TempDir(), "badges.db"), MaxOpenConns: 1, MaxIdleConns: 1, PersistShardNum: 1, PersistBufSize: 16}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.StopPersist(); db.Close() })
	owner, err := db.CreateOFUser(&db.OFUser{UserId: 2100022, SdkUid: 110022})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.GetOFGameByUserId(owner.UserId); err != nil {
		t.Fatal(err)
	}
	player := &model.Player{UserId: owner.UserId}
	player.Init(&wardrobeTestWire{replies: map[uint32]proto.Message{}}, "test")
	now := time.Now()
	mails, err := db.IssueWelcomeBadgeMails(owner.UserId, now)
	if err != nil || len(mails) != 14 {
		t.Fatalf("welcome mail count %d, %v", len(mails), err)
	}
	first, err := mails[0].Awards()
	if err != nil || len(first) != 16 {
		t.Fatalf("first attachments %v, %v", first, err)
	}
	player.GetItemModel().AddItemBase(first[0].ItemID, 2)
	awards, _, result := player.ClaimMailAttachments(mails, now)
	if result != pb.StatusCode_StatusCode_Ok || len(awards) != 218 || player.GetItemModel().GetItemBaseInfo(first[0].ItemID).Num != 2 {
		t.Fatalf("welcome claim status %v, new awards %d", result, len(awards))
	}
	if _, _, result = player.ClaimMailAttachments(mails, now); result == pb.StatusCode_StatusCode_Ok {
		t.Fatal("duplicate claim")
	}
	if added, err := db.IssueWelcomeBadgeMails(owner.UserId, now.Add(time.Hour)); err != nil || len(added) != 0 {
		t.Fatalf("duplicate delivery %v, %v", added, err)
	}
	saved, err := db.ReadOFGameBin(owner.UserId)
	if err != nil || len(saved) == 0 {
		t.Fatal("inventory snapshot", err)
	}
}
