package gdconf

import (
	"testing"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/excel"
)

func TestRerunSignatureRetainsGameplayAndArtwork(t *testing.T) {
	original := &excel.GachaInfoConfigure{ID: 3000, Index: 1, NewUIGachaType: 3, TextID: 3000, IconID: 3000, Method1ID: 3000, ConsumeItem1Num: 1}
	key, ok := rerunSignature(original)
	if !ok {
		t.Fatal("unlimited character banner missing")
	}
	rerun := pb.Clone(original).(*excel.GachaInfoConfigure)
	rerun.ID, rerun.Index, rerun.OpeningTime, rerun.ClosingTime = 903000, 30, "2026-11-01 00:00:00", "2027-02-09 23:59:59"
	if k, ok := rerunSignature(rerun); !ok || k != key || rerun.ID != 903000 {
		t.Fatal("same-content rerun did not match or config mutated")
	}
	for _, change := range []func(*excel.GachaInfoConfigure){
		func(r *excel.GachaInfoConfigure) { r.Method1ID++ },
		func(r *excel.GachaInfoConfigure) { r.BigGuaranteePoolID++ },
		func(r *excel.GachaInfoConfigure) { r.ConsumeItem1Num++ },
		func(r *excel.GachaInfoConfigure) { r.IconID++ },
		func(r *excel.GachaInfoConfigure) { r.CardPoolRange = []int32{3001} },
		func(r *excel.GachaInfoConfigure) { r.IsFree = true },
		func(r *excel.GachaInfoConfigure) { r.MaxTimes = 10 },
	} {
		v := pb.Clone(rerun).(*excel.GachaInfoConfigure)
		change(v)
		if k, eligible := rerunSignature(v); eligible && k == key {
			t.Fatal("distinct offer collapsed", v)
		}
	}
	first := &GachaData{Conf: original}
	first.Conf.OpeningTime, first.Conf.ClosingTime = "2025-04-01 00:00:00", "2025-04-14 23:59:59"
	next := &GachaData{Conf: rerun}
	g := Gacha{banners: [][]*GachaData{{first, next}}}
	for date, want := range map[string]*GachaData{"2025-03-31": nil, "2026-10-31": first, "2026-12-05": next, "2028-01-01": first} {
		now, _ := time.Parse(time.DateOnly, date)
		got := g.openBannersAt(now)
		if want == nil && len(got) != 0 || want != nil && (len(got) != 1 || got[0] != want) {
			t.Fatalf("wrong visible edition at %s", date)
		}
	}
}
