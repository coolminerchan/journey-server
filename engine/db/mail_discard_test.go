package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDiscardBroadcastPreview(t *testing.T) {
	if err := NewDB(&Option{Type: Sqlite, Dsn: filepath.Join(t.TempDir(), "mail.db"), MaxOpenConns: 1, PersistShardNum: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { StopPersist(); Close() })
	if err := db.Create(&OFUser{UserId: 1000001, SdkUid: 1}).Error; err != nil {
		t.Fatal(err)
	}
	content := BroadcastContent{Sender: "GM", Title: "Test", Content: "Test", Days: 1, Awards: []MailAward{{ItemID: 108, Num: 5}}}
	preview, err := PreviewBroadcastMail(content)
	if err != nil {
		t.Fatal(err)
	}
	const cancelled = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const sent = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for i := 0; i < 2; i++ {
		if delivered, err := DiscardBroadcastPreview(cancelled); delivered || err != nil {
			t.Fatalf("discard unsent: %v %v", delivered, err)
		}
	}
	if _, _, _, err := SendBroadcastMail(cancelled, content, preview.AudienceSHA, time.Now()); err == nil {
		t.Fatal("delayed send accepted after deletion")
	}
	_, letters, _, err := SendBroadcastMail(sent, content, preview.AudienceSHA, time.Now())
	if err != nil || len(letters) != 1 {
		t.Fatalf("expected one letter: %v", err)
	}
	if delivered, err := DiscardBroadcastPreview(sent); !delivered || err != nil {
		t.Fatalf("discard after delivery: %v %v", delivered, err)
	}
	if _, added, repeated, err := SendBroadcastMail(sent, content, preview.AudienceSHA, time.Now()); err != nil || !repeated || len(added) != 0 {
		t.Fatalf("original receipt unavailable: %v", err)
	}
	var stored []OFMail
	if err := db.Find(&stored).Error; err != nil || len(stored) != 1 || stored[0].SourceKey != "broadcast:"+sent || stored[0].Deleted || string(stored[0].Attachments) != string(letters[0].Attachments) {
		t.Fatalf("delivered letter or attachment changed: %v", err)
	}
	rows, err := RecentBroadcastMails()
	if err != nil || len(rows) != 1 || rows[0].ID != sent {
		t.Fatalf("history includes a discarded batch: %v", err)
	}
	out, err := BroadcastBatchOutcomes([]string{cancelled, sent})
	if err != nil || len(out.Discarded) != 1 || out.Discarded[0] != cancelled || len(out.Delivered) != 1 || out.Delivered[0] != sent {
		t.Fatalf("wrong outcomes: %+v, %v", out, err)
	}
	ids, err := DeliveredBroadcastIDs([]string{cancelled, sent})
	if err != nil || len(ids) != 1 || ids[0] != sent {
		t.Fatalf("unexpected delivery receipts: %v, %v", ids, err)
	}
}
