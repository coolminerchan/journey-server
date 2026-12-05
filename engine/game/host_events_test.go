package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHostEventClockAndBooking(t *testing.T) {
	const now int64 = 1800000000
	const clock int64 = 1200
	const first int64 = 1425
	if first*48 != 19*3600 || model.SceneClockEvening != first {
		t.Fatal("wire TOD")
	}
	for _, tc := range []struct{ delta, want int64 }{{10, first}, {220, first}, {250, first}, {1078, first}, {1079, first + 1708}, {3000, first + 2*1708}} {
		if got := nearestShow(now, clock, now+tc.delta, time.Second); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if got := nearestShow(now, first+1, now+2, time.Second); got != first+1708 {
		t.Fatal("past slot", got)
	}
	h, err := openHostEvents(filepath.Join(t.TempDir(), "events.json"), now, clock, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	in := eventInput{Target: now + 300, ID: "1425"}
	stale := in
	stale.ID = "old"
	if _, err = h.command("events-schedule", stale, now, clock, time.Second, nil); err == nil {
		t.Fatal("stale preview")
	}
	if _, err = h.command("events-schedule", in, now, clock, time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = h.command("events-schedule", in, now, clock, time.Second, nil); err == nil {
		t.Fatal("duplicate slot")
	}
	if fire, rem, err := h.tick(now+1, clock+1, time.Second); fire || rem || err != nil {
		t.Fatal("late reminder")
	}
	// A real-time estimate elapsing cannot itself trigger fireworks.
	if fire, _, _ := h.tick(now+225, first-1, time.Second); fire {
		t.Fatal("premature")
	}
	if fire, _, err := h.tick(now+228, first, time.Second); !fire || err != nil {
		t.Fatal("missing", err)
	}
	fresh, err := openHostEvents(h.path, now+229, 0, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if fire, _, _ := fresh.tick(now+230, first, time.Second); fire {
		t.Fatal("replayed")
	}
}
func TestHostEventReminderRestartCancel(t *testing.T) {
	const now int64 = 1800000000
	h, err := openHostEvents(filepath.Join(t.TempDir(), "events.json"), now, 0, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	in := eventInput{Target: now + 1400, ID: "1425"}
	if _, err = h.command("events-schedule", in, now, 0, time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if f, r, e := h.tick(now+1125, 1125, time.Second); f || !r || e != nil {
		t.Fatal(f, r, e)
	}
	if _, r, _ := h.tick(now+1126, 1126, time.Second); r {
		t.Fatal("duplicate reminder")
	}
	restarted, err := openHostEvents(h.path, now+1127, 0, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.book.Shows[0].Due != now+1127+1425 || !restarted.book.Shows[0].Reminded {
		t.Fatal("restart")
	}
	if f, r, e := restarted.tick(now+2252, 1125, time.Second); f || r || e != nil {
		t.Fatal("repeated reminder")
	}
	if _, err = restarted.command("events-cancel", eventInput{ID: restarted.book.Shows[0].ID}, now+2253, 1126, time.Second, nil); err != nil {
		t.Fatal(err)
	}
	if f, _, _ := restarted.tick(now+2552, 1425, time.Second); f {
		t.Fatal("cancelled fired")
	}
	missed, err := openHostEvents(h.path, now+9999, 0, time.Second)
	if err != nil || missed.book.Shows[0].Status != "cancelled" {
		t.Fatal(err)
	}
}
func TestHostEventAnnouncementAndSaveFailure(t *testing.T) {
	h := &hostEvents{}
	sent := 0
	push := func(msg string) int { sent++; return 4 }
	for _, x := range []string{"", "a\nb", "<tag>", strings.Repeat("字", 121)} {
		if _, err := h.command("events-announce", eventInput{Text: x}, 9000, 0, time.Second, push); err == nil {
			t.Fatal(x)
		}
	}
	r, err := h.command("events-announce", eventInput{Text: "全服提醒"}, 9000, 0, time.Second, push)
	if err != nil || r.(map[string]any)["online"] != 4 {
		t.Fatal(err, r)
	}
	if _, err = h.command("events-announce", eventInput{Text: "太快"}, 9299, 0, time.Second, push); err == nil || sent != 1 {
		t.Fatal("cooldown")
	}
	h.path = t.TempDir()
	if _, err = h.command("events-announce", eventInput{Text: "保存失败"}, 9300, 0, time.Second, push); err == nil || sent != 1 || h.book.LastNotice != 9000 {
		t.Fatal("publish despite failure")
	}
}

func TestHostEventPublicPlazaWire(t *testing.T) {
	public := func(k int) *ChannelInfo { return &ChannelInfo{channelType: k, noticeChan: make(chan pb.Message, 2)} }
	a, b, home, other := public(model.ChannelTypePublic), public(model.ChannelTypePublic), public(model.ChannelTypePrivate), public(model.ChannelTypePublic)
	g := &Game{wordInfo: &WordInfo{allScene: map[uint32]*SceneInfo{9999: {allChannel: map[uint32]*ChannelInfo{1: a, 2: b, 3: home}}, 1: {allChannel: map[uint32]*ChannelInfo{1: other}}}}}
	info := &proto.FireworksInfo{FireworksId: 10005, FireworksStartTime: 9000, FireworksDurationTime: 30}
	g.playPublicFireworks(9999, info)
	for _, room := range []*ChannelInfo{a, b} {
		if len(room.noticeChan) != 1 {
			t.Fatal("missing show")
		}
		wire, e := pb.Marshal(<-room.noticeChan)
		var got proto.FireworksStartNotice
		if e != nil || pb.Unmarshal(wire, &got) != nil || got.Status != 1 || !pb.Equal(got.FireworksInfo, info) {
			t.Fatal("wire")
		}
	}
	if len(home.noticeChan)+len(other.noticeChan) != 0 {
		t.Fatal("wrong scene or channel")
	}
}
