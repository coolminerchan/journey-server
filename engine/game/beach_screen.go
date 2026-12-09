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
var liveID = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
var beachGeneration atomic.Uint64

const beachQueueLimit = 12

type queuedScreenVideo struct {
	BV   string
	Part int
}

// One instance belongs to one occupied public scene/channel, on the game loop.
type channelScreen struct {
	Room     uint64
	Revision uint64
	Playback uint64
	LiveRoom string `json:",omitempty"`
	BV       string
	Part     int
	Queue    []queuedScreenVideo `json:",omitempty"`
	Started  int64
	Position *[3]float64
	Yaw      int
	lastEdit time.Time
}

func (c *channelScreen) playVideo(video queuedScreenVideo, now time.Time) {
	c.LiveRoom = ""
	c.BV, c.Part = video.BV, video.Part
	c.Started = now.UnixMilli()
	c.Playback++
}

func (c *channelScreen) nextVideo(now time.Time) bool {
	if len(c.Queue) == 0 {
		return false
	}
	c.playVideo(c.Queue[0], now)
	c.Queue = c.Queue[1:]
	return true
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
	if args[0] == "ended" && (len(args) == 3 || len(args) == 4) {
		if rev == c.Playback && c.BV != "" {
			if !c.nextVideo(now) {
				nextPart := 0
				if len(args) == 4 {
					nextPart, _ = strconv.Atoi(args[3])
				}
				if nextPart == c.Part+1 && nextPart <= 1000 {
					c.playVideo(queuedScreenVideo{c.BV, nextPart}, now)
				} else {
					c.BV, c.Part, c.Started = "", 0, 0
				}
			}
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
	case "play", "enqueue":
		if len(args) != 5 || !beachBV.MatchString(args[3]) {
			return "请输入有效的 BV 号"
		}
		part, err := strconv.Atoi(args[4])
		if err != nil || part < 1 || part > 1000 {
			return "分P编号无效"
		}
		video := queuedScreenVideo{args[3], part}
		if args[0] == "play" || c.BV == "" && c.LiveRoom == "" {
			c.playVideo(video, now)
		} else {
			if len(c.Queue) >= beachQueueLimit {
				return "点播队列已满"
			}
			for _, item := range c.Queue {
				if item == video {
					return "这段视频已在队列中"
				}
			}
			c.Queue = append(c.Queue, video)
		}
	case "next":
		if len(args) != 3 || !c.nextVideo(now) {
			return "点播队列为空"
		}
	case "live":
		if len(args) != 4 || !liveID.MatchString(args[3]) {
			return "直播间号无效"
		}
		c.LiveRoom, c.BV, c.Part = args[3], "", 0
		c.Started = now.UnixMilli()
		c.Playback++
	case "stop":
		if len(args) != 3 {
			return "操作格式无效"
		}
		c.LiveRoom = ""
		c.BV = ""
		c.Part = 0
		c.Started = 0
		c.Queue = nil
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
const beachHelp = "用 /点播 BV号 立即播放，/排队 BV号 加入队列，BV号后可加空格和分P数字。用 /下一条 播放队首，/停播 停播并清空队列。直播用 /直播 房间号。在花园广场用 /传送屏幕 搬屏幕。"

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

func beachLiveRoom(input string) (string, bool) {
	if liveID.MatchString(input) {
		return input, true
	}
	u, err := url.Parse(input)
	if err != nil || u.Scheme != "https" || u.Host != "live.bilibili.com" || u.User != nil {
		return "", false
	}
	id := strings.TrimPrefix(strings.TrimSuffix(u.EscapedPath(), "/"), "/")
	return id, liveID.MatchString(id)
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
	case "/直播":
		if len(fields) != 2 {
			return beachHelp
		}
		id, ok := beachLiveRoom(fields[1])
		if !ok {
			return "请输入 B 站直播间号或完整直播间链接"
		}
		verb, tail = "live", []string{id}
		reply = "本频道已选择 B 站直播间 " + id + "。"
	case "/大屏":
		if c.LiveRoom != "" {
			return "正在看直播间 " + c.LiveRoom + "。" + beachHelp
		}
		if c.BV == "" {
			return "当前空闲。" + beachHelp
		}
		return "正在播放 " + c.BV + "（P" + strconv.Itoa(c.Part) + "）。" + beachHelp
	case "/点播", "/排队":
		id, part, ok := beachVideo(fields[1:])
		if !ok {
			return beachHelp
		}
		verb, tail = "play", []string{id, strconv.Itoa(part)}
		reply = "正在点播 " + id + "（P" + tail[1] + "）。"
		if fields[0] == "/排队" && (c.BV != "" || c.LiveRoom != "") {
			verb, reply = "enqueue", "已加入本频道队列："+id+"（P"+tail[1]+"）。"
		}
	case "/下一条":
		if len(fields) != 1 {
			return beachHelp
		}
		verb, reply = "next", "正在播放队列里的下一条。"
	case "/停播":
		if len(fields) != 1 {
			return beachHelp
		}
		if c.BV == "" && c.LiveRoom == "" {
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
