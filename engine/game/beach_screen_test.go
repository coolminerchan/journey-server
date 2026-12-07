package game

import (
	"encoding/json"
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestChannelBeachScreen(t *testing.T) {
	var c, other channelScreen
	now := time.Unix(1700000000, 0)
	pos := &proto.Vector3{X: 120, Y: 30, Z: 400, DecimalPlaces: 2}
	op := func(args ...string) string { now = now.Add(time.Second); return c.command(args, pos, now) }
	if op("read") != "" || c.BV != "" {
		t.Fatal("idle")
	}
	room := strconv.FormatUint(c.Room, 10)
	if op("play", room, "0", "BV1B7411m7LV", "1") != "" || c.Revision != 1 {
		t.Fatal("first viewer")
	}
	start := c.Started
	if op("read") != "" || c.Started != start {
		t.Fatal("late join")
	}
	if op("move", room, "1", "90") != "" || c.Position == nil || c.Position[0] != 5.2 || c.BV == "" || c.Started != start {
		t.Fatal("move during playback", c)
	}
	if op("play", room, "1", "BV1B7411m7LV", "1") == "" {
		t.Fatal("stale update accepted")
	}
	if op("play", room, "2", "https://invalid/", "1") == "" || c.Revision != 2 {
		t.Fatal("bad input")
	}
	if op("play", room, "2", "BV1B7411m7LV", "2") != "" {
		t.Fatal("second viewer")
	}
	if op("ended", room, "1") != "" || c.BV == "" {
		t.Fatal("old end stopped new video")
	}
	if op("ended", room, "2") != "" || c.BV != "" || c.Started != 0 {
		t.Fatal("ended did not blank")
	}
	if op("play", room, "4", "BV1B7411m7LV", "1") != "" || op("stop", room, "5") != "" || c.BV != "" {
		t.Fatal("stop")
	}
	other.command([]string{"read"}, pos, now)
	if other.Room == c.Room || other.Position != nil || other.BV != "" {
		t.Fatal("channel isolation")
	}
	if other.command(strings.Fields("play "+room+" 0 BV1B7411m7LV 1"), pos, now) == "" {
		t.Fatal("old room writes accepted")
	}
}

func TestBeachScreenRequiresCurrentPublicMember(t *testing.T) {
	g := &Game{}
	ch := &ChannelInfo{channelType: model.ChannelTypePublic, SceneInfo: &SceneInfo{SceneId: 9999}, allPlayer: map[uint32]*ScenePlayer{}}
	add := func(id uint32) *model.Player {
		p := &model.Player{Online: true}
		p.UserId = id
		sp := &ScenePlayer{Player: p, CurScene: &model.ScenePlayerInfo{Player: p, Pos: &proto.Vector3{}}, channelInfo: ch}
		ch.allPlayer[id] = sp
		g.getWordInfo().allScenePlayer.Store(id, sp)
		return p
	}
	a, b := add(1), add(2)
	read := func(p *model.Player, cmd string) screenView {
		var v screenView
		if err := json.Unmarshal([]byte(g.beachScreenReply(p, beachPrefix+cmd)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := read(a, "read")
	if v.Room == 0 || v.BV != "" {
		t.Fatal(v)
	}
	if got := read(b, "play "+strconv.FormatUint(v.Room, 10)+" 0 BV1B7411m7LV 1"); got.Error != "" || got.BV == "" {
		t.Fatal(got)
	}
	if read(a, "read").BV != "BV1B7411m7LV" {
		t.Fatal("missing shared playback")
	}
	delete(ch.allPlayer, b.UserId)
	if read(b, "read").Room != 0 {
		t.Fatal("departed member")
	}
	ch.channelType = model.ChannelTypePrivate
	if read(a, "read").Room != 0 {
		t.Fatal("private room")
	}
	ch.channelType = model.ChannelTypePublic
	ch.SceneInfo.SceneId = 1001
	ch.beachScreen = channelScreen{}
	for _, command := range []string{"read", "play 1 0 BV1B7411m7LV 1", "move 1 0 90", "stop 1 0"} {
		if got := read(a, command); got.Room != 0 || got.Error == "" || ch.beachScreen.Room != 0 {
			t.Fatal("screen outside the plaza", command, got)
		}
	}
}

func TestBeachChatVideo(t *testing.T) {
	for _, entry := range []struct {
		input string
		part  int
	}{
		{"BV1B7411m7LV", 1}, {"BV1B7411m7LV 2", 2},
		{"https://www.bilibili.com/video/BV1B7411m7LV/?p=3&share_source=copy_web", 3},
		{"https://bilibili.com/video/BV1B7411m7LV", 1},
		{"BV1B7411m7LV 0", 0}, {"https://other.test/video/BV1B7411m7LV", 0},
		{"https://www.bilibili.com/video/BV1B7411m7LV?p=1&p=2", 0},
		{"https://www.bilibili.com/video/BV1B7411m7LV?p=3 2", 0}, {"BV1B7411m7LV 1001", 0},
	} {
		id, n, ok := beachVideo(strings.Fields(entry.input))
		if ok != (entry.part > 0) || (ok && (id != "BV1B7411m7LV" || n != entry.part)) {
			t.Fatal(entry.input, id, n, ok)
		}
	}
}

func TestBeachChatStageAndPlaza(t *testing.T) {
	g := &Game{}
	type member struct {
		p  *model.Player
		ch *ChannelInfo
	}
	join := func(uid, scene uint32) member {
		p := &model.Player{Online: true}
		p.UserId = uid
		ch := &ChannelInfo{channelType: model.ChannelTypePublic, SceneInfo: &SceneInfo{SceneId: scene}, allPlayer: map[uint32]*ScenePlayer{}}
		sp := &ScenePlayer{Player: p, CurScene: &model.ScenePlayerInfo{Player: p, Pos: &proto.Vector3{}}, channelInfo: ch}
		ch.allPlayer[uid] = sp
		g.getWordInfo().allScenePlayer.Store(uid, sp)
		return member{p, ch}
	}
	plaza, stage, other := join(21, 9999), join(22, 1000), join(23, 1000)
	now := time.Now().Add(-time.Minute)
	call := func(m member, cmd string) string {
		now = now.Add(time.Second)
		return g.plazaChat(m.p, strings.Fields(cmd), now)
	}
	view := func(m member, cmd string) screenView {
		var v screenView
		if err := json.Unmarshal([]byte(g.beachScreenReply(m.p, beachPrefix+cmd)), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if reply := call(stage, "/点播 https://www.bilibili.com/video/BV1B7411m7LV/?p=2"); !strings.Contains(reply, "P2") {
		t.Fatal(reply)
	}
	sv := view(stage, "read")
	if sv.Part != 2 || sv.BV == "" || view(plaza, "read").BV != "" || view(other, "read").BV != "" {
		t.Fatal("stage isolation")
	}
	move := func(m member) screenView {
		v := view(m, "read")
		return view(m, "move "+strconv.FormatUint(v.Room, 10)+" "+strconv.FormatUint(v.Revision, 10)+" 90")
	}
	if got := move(stage); got.Error == "" || got.Position != nil || got.Revision != sv.Revision {
		t.Fatal("stage moved")
	}
	call(plaza, "/点播 BV1B7411m7LV")
	before := view(plaza, "read")
	if call(stage, "/传送屏幕") != "罗塔大舞台使用固定屏幕" || call(plaza, "/传送屏幕 90") != beachHelp {
		t.Fatal("invalid summon context")
	}
	if call(plaza, "/传送屏幕") == "" || view(plaza, "read").Revision != before.Revision {
		t.Fatal("moved without a heading")
	}
	actor := plaza.ch.allPlayer[plaza.p.UserId].CurScene
	actor.SetPos(&proto.Vector3{X: 1000, Y: 200, Z: 900, DecimalPlaces: 2})
	actor.SetRot(&proto.Vector3{Y: -9000, DecimalPlaces: 2})
	if !strings.Contains(call(plaza, "/传送屏幕"), "搬到") {
		t.Fatal("summon refused")
	}
	after := view(plaza, "read")
	if after.Position == nil || *after.Position != [3]float64{6, 2, 9} || after.Yaw != 180 ||
		after.Playback != before.Playback || after.Started != before.Started || after.BV != before.BV ||
		after.Revision != before.Revision+1 || view(other, "read").Position != nil {
		t.Fatal("unexpected summoned screen", after)
	}
	if v := move(plaza); v.Error != "" || v.Position == nil || v.BV == "" {
		t.Fatal("plaza move", v)
	}
	call(stage, "/停播")
	if view(plaza, "read").BV == "" || view(stage, "read").BV != "" {
		t.Fatal("stop crossed rooms")
	}
	for _, m := range []member{plaza, stage} {
		m.ch.channelType = model.ChannelTypePrivate
		if call(m, "/点播 BV1B7411m7LV") != plazaOnly {
			t.Fatal("private")
		}
	}
}
