package db

import (
	"gucooing/lolo/pkg/upgradematerials"
	"testing"
)

func TestRetiredStarTokenMail(t *testing.T) {
	if len(upgradematerials.All) != 88 {
		t.Fatalf("current catalog %d", len(upgradematerials.All))
	}
	for _, id := range []uint32{31203, 31204, 31301, 32203, 33201, 34201, 34303} {
		if MailAwardSupported(id) {
			t.Fatalf("new mail offers %d", id)
		}
	}
	if !MailAwardSupported(32204) || !MailAwardSupported(134) || !MailAwardSupported(6044) {
		t.Fatal("released limited character or anniversary item omitted")
	}
	m := OFMail{SourceKey: "broadcast:previous:1", Attachments: []byte(`[{"item_id":31203,"num":9999},{"item_id":191,"num":2}]`)}
	if a, e := m.Awards(); e != nil || len(a) != 2 {
		t.Fatalf("previously issued mail: %v", e)
	}
	m.SourceKey = "other"
	if _, e := m.Awards(); e == nil {
		t.Fatal("unexpected legacy source accepted")
	}
}
