package game

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
)

// These request/reply messages use the existing authenticated game session.
// They never enter room chat, chat history, or another player's inbox.
const beachPrefix = "/studio tv1 "
const gardenPlazaScene = 9999
const rotaStageScene = 1000

var beachBV = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)
var beachGeneration atomic.Uint64

// One instance belongs to one occupied public scene/channel, on the game loop.
type channelScreen struct {
	Room     uint64
	Revision uint64
	Playback uint64
	BV       string
	Part     int
	Started  int64
	Position *[3]float64
	Yaw      int
	lastEdit time.Time
}

type screenView struct {
	Version int
	channelScreen
	Now   int64
	Scene uint32
	Error string
}

func screenPosition(pos *proto.Vector3) *[3]float64 {
	if pos == nil || pos.DecimalPlaces > 9 {
		return nil
	}
	scale := math.Pow10(int(pos.DecimalPlaces))
	if pos.DecimalPlaces == 0 {
		scale = 100
	}
	return &[3]float64{float64(pos.X) / scale, float64(pos.Y) / scale, float64(pos.Z) / scale}
}

func (c *channelScreen) command(args []string, pos *proto.Vector3, now time.Time) string {
	if c.Room == 0 {
		c.Room = beachGeneration.Add(1)
	}
	if len(args) == 1 && args[0] == "read" {
		return ""
	}
	if len(args) < 3 {
		return "操作格式无效"
	}
	room, e1 := strconv.ParseUint(args[1], 10, 64)
	rev, e2 := strconv.ParseUint(args[2], 10, 64)
	if e1 != nil || e2 != nil || room != c.Room {
		return "频道已切换"
	}
	if args[0] == "ended" && len(args) == 3 {
		if rev == c.Playback && c.BV != "" {
			c.BV = ""
			c.Part = 0
			c.Started = 0
			c.Revision++
		}
		return ""
	}
	if rev != c.Revision {
		return "屏幕刚刚有变动，请重试"
	}
	if now.Sub(c.lastEdit) < 400*time.Millisecond {
		return "请稍后重试"
	}
	switch args[0] {
	case "play":
		if len(args) != 5 || !beachBV.MatchString(args[3]) {
			return "请输入有效的 BV 号"
		}
		part, err := strconv.Atoi(args[4])
		if err != nil || part < 1 || part > 1000 {
			return "分P编号无效"
		}
		c.BV = args[3]
		c.Part = part
		c.Started = now.UnixMilli()
		c.Playback++
	case "stop":
		if len(args) != 3 {
			return "操作格式无效"
		}
		c.BV = ""
		c.Part = 0
		c.Started = 0
	case "move":
		if len(args) != 4 {
			return "操作格式无效"
		}
		yaw, err := strconv.Atoi(args[3])
		at := screenPosition(pos)
		if err != nil || yaw < 0 || yaw >= 360 || at == nil {
			return "等待角色位置同步"
		}
		radians := float64(yaw) * math.Pi / 180
		at[0] += 4 * math.Sin(radians)
		at[2] += 4 * math.Cos(radians)
		c.Position = at
		// The original LED mesh faces local -X. Point its lit side back at the viewer.
		c.Yaw = (yaw + 270) % 360
	default:
		return "操作格式无效"
	}
	c.lastEdit = now
	c.Revision++
	return ""
}

const plazaOnly = "大屏仅在花园广场和罗塔大舞台的公共频道开放"
const beachHelp = "用 /点播 BV号 或 /点播 B站视频链接 点播，用 /停播 关闭。BV号后可加空格和分P数字。在花园广场用 /传送屏幕 将大屏搬到面前。"

func (g *Game) plazaMember(p *model.Player) *ScenePlayer {
	sp := g.getWordInfo().getScenePlayer(p)
	if !p.Online || p.NetFreeze || sp == nil || sp.Player != p || sp.CurScene == nil || sp.channelInfo == nil {
		return nil
	}
	c := sp.channelInfo
	if c.channelType != model.ChannelTypePublic || c.SceneInfo == nil || (c.SceneInfo.SceneId != gardenPlazaScene && c.SceneInfo.SceneId != rotaStageScene) || c.allPlayer[p.UserId] != sp {
		return nil
	}
	return sp
}

func (g *Game) beachScreenReply(p *model.Player, text string) string {
	now := time.Now()
	v := screenView{Version: 1, Now: now.UnixMilli()}
	if sp := g.plazaMember(p); sp != nil && len(text) <= 120 {
		c := sp.channelInfo
		args := strings.Fields(strings.TrimPrefix(text, beachPrefix))
		if c.SceneInfo.SceneId == rotaStageScene && len(args) > 0 && args[0] == "move" {
			v.Error = "罗塔大舞台使用固定屏幕"
		} else {
			v.Error = c.beachScreen.command(args, sp.CurScene.GetPos(), now)
		}
		v.channelScreen = c.beachScreen
		v.Scene = c.SceneInfo.SceneId
	} else {
		v.Error = plazaOnly
	}
	data, _ := json.Marshal(v)
	return string(data)
}

// Parse a video identifier locally. The server never resolves user-supplied URLs.
func beachVideo(args []string) (string, int, bool) {
	if len(args) < 1 || len(args) > 2 {
		return "", 0, false
	}
	id, part := args[0], "1"
	if !beachBV.MatchString(id) {
		u, err := url.Parse(id)
		if err != nil || u.Scheme != "https" || u.User != nil || (u.Host != "www.bilibili.com" && u.Host != "bilibili.com") {
			return "", 0, false
		}
		segments := strings.Split(strings.TrimSuffix(u.EscapedPath(), "/"), "/")
		if len(segments) != 3 || segments[0] != "" || segments[1] != "video" || !beachBV.MatchString(segments[2]) {
			return "", 0, false
		}
		id = segments[2]
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return "", 0, false
		}
		if p, ok := query["p"]; ok {
			if len(p) != 1 || len(args) == 2 {
				return "", 0, false
			}
			part = p[0]
		}
	}
	if len(args) == 2 {
		part = args[1]
	}
	n, err := strconv.ParseUint(part, 10, 16)
	return id, int(n), err == nil && n > 0 && n <= 1000
}

func (g *Game) plazaChat(p *model.Player, fields []string, now time.Time) string {
	sp := g.plazaMember(p)
	if sp == nil {
		return plazaOnly
	}
	c := &sp.channelInfo.beachScreen
	var tail []string
	verb, reply := "stop", "本频道已停播。"
	switch fields[0] {
	case "/传送屏幕":
		if len(fields) != 1 {
			return beachHelp
		}
		if sp.channelInfo.SceneInfo.SceneId != gardenPlazaScene {
			return "罗塔大舞台使用固定屏幕"
		}
		rot := screenPosition(sp.CurScene.GetRot())
		if rot == nil || sp.CurScene.GetPos() == nil {
			return "等待角色位置和朝向同步，请向前走一步再试。"
		}
		yaw := (int(math.Round(rot[1]))%360 + 360) % 360
		verb, tail = "move", []string{strconv.Itoa(yaw)}
		reply = "已将本频道的大屏搬到你面前。"
	case "/大屏":
		if c.BV == "" {
			return "当前空闲。" + beachHelp
		}
		return "正在播放 " + c.BV + "（P" + strconv.Itoa(c.Part) + "）。" + beachHelp
	case "/点播":
		id, part, ok := beachVideo(fields[1:])
		if !ok {
			return beachHelp
		}
		verb, tail = "play", []string{id, strconv.Itoa(part)}
		reply = "正在点播 " + id + "（P" + tail[1] + "）。"
	case "/停播":
		if len(fields) != 1 {
			return beachHelp
		}
		if c.BV == "" {
			return "本频道的大屏已经空闲。"
		}
	default:
		return beachHelp
	}
	pos := sp.CurScene.GetPos()
	c.command([]string{"read"}, pos, now)
	args := []string{verb, strconv.FormatUint(c.Room, 10), strconv.FormatUint(c.Revision, 10)}
	if problem := c.command(append(args, tail...), pos, now); problem != "" {
		return problem
	}
	return reply
}
