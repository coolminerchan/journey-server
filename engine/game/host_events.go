package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

// tick and wall times are kept separate: a busy world can advance more
// slowly than wall time. Only crossing the chosen scene clock slot fires it.
type hostShow struct {
	ID       string `json:"id"`
	Target   int64  `json:"target"`
	Due      int64  `json:"due"`
	Status   string `json:"status"`
	Reminded bool   `json:"reminded"`
	slot     int64
}
type eventBook struct {
	Shows      []hostShow `json:"shows"`
	LastNotice int64      `json:"last_notice"`
	LastText   string     `json:"last_text,omitempty"`
}
type hostEvents struct {
	book eventBook
	path string
}
type eventInput struct {
	Target int64  `json:"target,omitempty"`
	ID     string `json:"id,omitempty"`
	Text   string `json:"text,omitempty"`
}
type eventTask struct {
	op    string
	input eventInput
	reply chan funcTaskResult
}

func (*eventTask) UserID() uint32 { return 0 }

func (b *mailAdminBridge) hostEventCommand(op string, input eventInput) (any, string) {
	t := &eventTask{op: op, input: input, reply: make(chan funcTaskResult, 1)}
	select {
	case b.game.gateTaskChan <- t:
	case <-b.game.doneChan:
		return nil, "服务正在关闭"
	}
	select {
	case r := <-t.reply:
		if r.err != nil {
			return nil, r.err.Error()
		}
		return r.msg, ""
	case <-b.game.doneChan:
		return nil, "服务正在关闭"
	}
}

func openHostEvents(path string, now int64, clock int64, step time.Duration) (*hostEvents, error) {
	h := &hostEvents{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 || json.Unmarshal(raw, &h.book) != nil || len(h.book.Shows) > 256 {
		return nil, errors.New("烟花和公告记录无法读取")
	}
	// The scene clock starts a new cycle when the engine restarts. Re-anchor
	// future plans and retire missed ones without playing them at login.
	next := h.snapshot()
	for i := range next.Shows {
		s := &next.Shows[i]
		if s.Status != "pending" {
			continue
		}
		if s.Due <= now {
			s.Status = "missed"
			continue
		}
		s.slot = nearestShow(now, clock, s.Target, step)
		s.Due = estimateEvent(now, clock, s.slot, step)
	}
	if err := h.save(next); err != nil {
		return nil, err
	}
	return h, nil
}
func (h *hostEvents) snapshot() eventBook { v := h.book; v.Shows = slices.Clone(v.Shows); return v }
func (h *hostEvents) save(next eventBook) error {
	if h.path != "" {
		dir := filepath.Dir(h.path)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, ".host-events-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		err = json.NewEncoder(f).Encode(next)
		if err == nil {
			err = f.Sync()
		}
		cerr := f.Close()
		if err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if err = os.Rename(f.Name(), h.path); err != nil {
			return err
		}
	}
	h.book = next
	return nil
}
func estimateEvent(now, clock, slot int64, step time.Duration) int64 {
	return now + int64((time.Duration(slot-clock)*step).Round(time.Second)/time.Second)
}
func nearestShow(now, clock, target int64, step time.Duration) int64 {
	first := clock/model.SceneClockPeriod*model.SceneClockPeriod + model.SceneClockEvening
	if first <= clock {
		first += model.SceneClockPeriod
	}
	wanted := clock + int64(time.Duration(target-now)*time.Second/step)
	if wanted <= first {
		return first
	}
	return first + ((wanted-first+model.SceneClockPeriod/2)/model.SceneClockPeriod)*model.SceneClockPeriod
}
func (h *hostEvents) view(now, clock int64, step time.Duration) eventBook {
	result := h.snapshot()
	for i := range result.Shows {
		if s := &result.Shows[i]; s.Status == "pending" {
			s.Due = estimateEvent(now, clock, s.slot, step)
		}
	}
	return result
}

func (h *hostEvents) command(op string, in eventInput, now, clock int64, step time.Duration, broadcast func(string) int) (any, error) {
	if h == nil {
		return nil, errors.New("当前实例的烟花与公告记录不可用，请检查服务端日志")
	}
	next := h.snapshot()
	switch op {
	case "events-state":
		return h.view(now, clock, step), nil
	case "events-preview", "events-schedule":
		if in.Target <= now || in.Target > now+30*86400 {
			return nil, errors.New("请选择未来 30 天内的北京时间")
		}
		slot := nearestShow(now, clock, in.Target, step)
		s := hostShow{ID: fmt.Sprintf("show-%d", in.Target), Target: in.Target, Due: estimateEvent(now, clock, slot, step), slot: slot, Status: "pending"}
		if op == "events-preview" {
			return s, nil
		}
		if in.ID != fmt.Sprint(slot) {
			return nil, errors.New("游戏时钟已变化，请重新预览燃放时间")
		}
		next.Shows = slices.DeleteFunc(next.Shows, func(old hostShow) bool { return old.Status != "pending" && old.Due < now-7*86400 })
		for _, old := range next.Shows {
			if old.Status == "pending" && (old.slot == slot || old.Target == in.Target) {
				return nil, errors.New("该场次已安排，请查看下方计划")
			}
		}
		// A cancelled target may be booked again; keep its old receipt distinct.
		for _, old := range next.Shows {
			if old.ID == s.ID {
				s.ID += "r"
			}
		}
		if len(next.Shows) >= 240 {
			return nil, errors.New("已达到烟花记录上限，请稍后再安排")
		}
		next.Shows = append(next.Shows, s)
	case "events-cancel":
		idx := slices.IndexFunc(next.Shows, func(s hostShow) bool { return s.ID == in.ID && s.Status == "pending" })
		if idx < 0 {
			return nil, errors.New("该场次已结束或已取消")
		}
		next.Shows[idx].Status = "cancelled"
	case "events-announce":
		msg := strings.TrimSpace(in.Text)
		if msg == "" || utf8.RuneCountInString(msg) > 120 || strings.IndexFunc(msg, unicode.IsControl) >= 0 || strings.ContainsAny(msg, "<>") {
			return nil, errors.New("请填写 1 至 120 字的单行纯文字公告")
		}
		if next.LastNotice > 0 && now-next.LastNotice < 300 {
			return nil, errors.New("两条自定义公告至少间隔 5 分钟")
		}
		next.LastNotice = now
		next.LastText = msg
		if err := h.save(next); err != nil {
			return nil, err
		}
		return map[string]any{"online": broadcast(msg), "state": h.view(now, clock, step)}, nil
	default:
		return nil, errors.New("未知的管理操作")
	}
	if err := h.save(next); err != nil {
		return nil, err
	}
	return h.view(now, clock, step), nil
}

func (h *hostEvents) tick(now, clock int64, step time.Duration) (fire, remind bool, err error) {
	if h == nil {
		return false, false, nil
	}
	next := h.snapshot()
	dirty := false
	for i := range next.Shows {
		s := &next.Shows[i]
		if s.Status != "pending" {
			continue
		}
		// Re-evaluate distant plans against the running scene clock. Timer drift
		// across days must not lock a plan to yesterday's wall-time estimate.
		if !s.Reminded && s.slot > clock && s.Target-now > 300 {
			revised := nearestShow(now, clock, s.Target, step)
			if revised != s.slot {
				s.slot = revised
				s.Due = estimateEvent(now, clock, revised, step)
				dirty = true
			}
		}
		remaining := time.Duration(s.slot-clock) * step
		switch {
		case remaining <= 0:
			s.Due = now
			dirty = true
			if remaining >= -5*time.Second {
				s.Status = "fired"
				fire = true
			} else {
				s.Status = "missed"
			}
		case !s.Reminded && remaining <= 5*time.Minute:
			s.Reminded = true
			dirty = true
			// A short-notice booking never receives a misleading five-minute alert.
			if remaining >= 4*time.Minute+55*time.Second {
				remind = true
			}
		}
	}
	if dirty {
		if err = h.save(next); err != nil {
			return false, false, err
		}
	}
	return fire, remind, nil
}
func (g *Game) broadcastEvent(text string) int {
	n := 0
	msg := &proto.GmNotice{Status: 1, Notice: []string{text}}
	for _, p := range g.userMap {
		if p.Online && !p.NetFreeze {
			g.send(p, 0, msg)
			n++
		}
	}
	return n
}
func (g *Game) eventCommand(t *eventTask) {
	if (t.op == "events-preview" || t.op == "events-schedule") && g.fireworks == nil {
		t.reply <- funcTaskResult{err: errors.New("烟花配置不可用，请检查服务端日志")}
		return
	}
	now := time.Now().Unix()
	clock, step := g.worldTask.SceneClock()
	value, err := g.hostEvents.command(t.op, t.input, now, clock, step, g.broadcastEvent)
	if t.op == "events-preview" && err == nil {
		s := value.(hostShow)
		value = map[string]any{"due": s.Due, "target": s.Target, "id": fmt.Sprint(s.slot)}
	}
	t.reply <- funcTaskResult{msg: value, err: err}
}
func (g *Game) hostFireworksTick(now time.Time) bool {
	if g.hostEvents == nil {
		return false
	}
	clock, step := g.worldTask.SceneClock()
	fire, remind, err := g.hostEvents.tick(now.Unix(), clock, step)
	if err != nil {
		log.Game.Warnf("烟花计划保存失败: %v", err)
		return false
	}
	if remind {
		g.broadcastEvent("主广场烟花约 5 分钟后开始，欢迎前往公共频道观看。")
	}
	return fire
}
