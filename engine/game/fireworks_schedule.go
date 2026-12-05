package game

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"gucooing/lolo/config"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

var fireworksBeijing = time.FixedZone("Asia/Shanghai", 8*60*60)

type fireworksState struct {
	Pending map[string]int64 `json:"pending"`
	Fired   map[string]int64 `json:"fired"`
}
type fireworksScheduler struct {
	config   config.FireworksSchedule
	state    fireworksState
	path     string
	previous time.Time
}

func newFireworksScheduler(settings *config.FireworksSchedule, path string, now time.Time) (*fireworksScheduler, error) {
	cfg := config.FireworksSchedule{Hours: []int{20, 22}, SceneID: 9999, FireworksID: 10005, NightStartHour: 18, NightEndHour: 6}
	if settings != nil {
		cfg.Enabled = settings.Enabled
		if settings.Hours != nil {
			cfg.Hours = append([]int{}, settings.Hours...)
		}
		if settings.SceneID != 0 {
			cfg.SceneID = settings.SceneID
		}
		if settings.FireworksID != 0 {
			cfg.FireworksID = settings.FireworksID
		}
		if settings.NightStartHour != 0 {
			cfg.NightStartHour = settings.NightStartHour
		}
		if settings.NightEndHour != 0 {
			cfg.NightEndHour = settings.NightEndHour
		}
	}
	seen := map[int]bool{}
	for _, hour := range cfg.Hours {
		if hour < 0 || hour > 23 || seen[hour] {
			return nil, errors.New("烟花时间必须是不重复的北京时间小时")
		}
		seen[hour] = true
	}
	if cfg.NightStartHour < 0 || cfg.NightStartHour > 23 || cfg.NightEndHour < 0 || cfg.NightEndHour > 23 || cfg.NightStartHour == cfg.NightEndHour {
		return nil, errors.New("烟花入夜时段配置无效")
	}
	s := &fireworksScheduler{config: cfg, path: path, previous: now, state: fireworksState{Pending: map[string]int64{}, Fired: map[string]int64{}}}
	if raw, err := os.ReadFile(path); err == nil {
		if len(raw) > 1<<20 || json.Unmarshal(raw, &s.state) != nil {
			return nil, errors.New("烟花调度记录无效")
		}
		if s.state.Pending == nil {
			s.state.Pending = map[string]int64{}
		}
		if s.state.Fired == nil {
			s.state.Fired = map[string]int64{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *fireworksScheduler) tick(now time.Time, gameHour int64) ([]*proto.FireworksInfo, error) {
	if s == nil {
		return nil, nil
	}
	if s.config.Enabled != nil && !*s.config.Enabled {
		s.previous = now
		return nil, nil
	}
	if now.Before(s.previous) {
		s.previous = now
		return nil, nil
	}
	local := now.In(fireworksBeijing)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, fireworksBeijing)
	// Only the current scheduled slot may wait for game night. Older slots
	// expire when the next one is due instead of forming a playback queue.
	var latest time.Time
	for _, date := range []time.Time{day.AddDate(0, 0, -1), day} {
		for _, hour := range s.config.Hours {
			at := date.Add(time.Duration(hour) * time.Hour)
			if !at.After(now) && at.After(latest) {
				latest = at
			}
		}
	}
	next := fireworksState{Pending: map[string]int64{}, Fired: map[string]int64{}}
	cutoff := now.Add(-72 * time.Hour).Unix()
	for key, stamp := range s.state.Pending {
		if !latest.IsZero() && key == latest.Format("2006-01-02T15") && stamp == latest.Unix() {
			next.Pending[key] = stamp
		}
	}
	for key, stamp := range s.state.Fired {
		if stamp >= cutoff {
			next.Fired[key] = stamp
		}
	}
	changed := len(next.Pending) != len(s.state.Pending) || len(next.Fired) != len(s.state.Fired)
	// A normal one-second timer may run slightly late, but a long suspension
	// must not arm shows whose scheduled time passed while the process slept.
	if !latest.IsZero() && now.Sub(s.previous) <= time.Minute && latest.After(s.previous) {
		key := latest.Format("2006-01-02T15")
		if next.Fired[key] == 0 && next.Pending[key] == 0 {
			next.Pending[key] = latest.Unix()
			changed = true
		}
	}
	night := gameHour >= int64(s.config.NightStartHour) || gameHour < int64(s.config.NightEndHour)
	if s.config.NightStartHour < s.config.NightEndHour {
		night = gameHour >= int64(s.config.NightStartHour) && gameHour < int64(s.config.NightEndHour)
	}
	ready := []string{}
	if night {
		for key := range next.Pending {
			ready = append(ready, key)
		}
	}
	for _, key := range ready {
		delete(next.Pending, key)
		next.Fired[key] = now.Unix()
		changed = true
	}
	if !changed {
		s.previous = now
		return nil, nil
	}
	if s.path != "" {
		if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(next)
		file, err := os.CreateTemp(filepath.Dir(s.path), ".fireworks-state-*.json")
		if err != nil {
			return nil, err
		}
		name := file.Name()
		defer os.Remove(name)
		if _, err = file.Write(raw); err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
		if err = os.Rename(name, s.path); err != nil {
			return nil, err
		}
	}
	s.state = next
	s.previous = now
	shows := make([]*proto.FireworksInfo, 0, len(ready))
	for range ready {
		// This field is the client's start-acceptance window. The existing
		// FireworksPartyMono coroutine plays its asset timeline once and ends
		// naturally; no timer restarts it or cuts its animation at this limit.
		shows = append(shows, &proto.FireworksInfo{FireworksId: s.config.FireworksID, FireworksStartTime: now.Unix(), FireworksDurationTime: 30})
	}
	return shows, nil
}

func (g *Game) scheduledFireworks(now time.Time) {
	if g.fireworks == nil || g.worldTask == nil {
		return
	}
	manual := g.hostFireworksTick(now)
	shows, err := g.fireworks.tick(now, g.worldTask.Hour())
	if err != nil {
		log.Game.Warnf("烟花调度记录保存失败，未触发燃放: %v", err)
	}
	// The host panel advertises the main plaza. A customized legacy auto-show
	// destination must not redirect an explicitly booked plaza show.
	if manual && (len(shows) == 0 || g.fireworks.config.SceneID != 9999 || g.fireworks.config.FireworksID != 10005) {
		g.playPublicFireworks(9999, &proto.FireworksInfo{FireworksId: 10005, FireworksStartTime: now.Unix(), FireworksDurationTime: 30})
	}
	for _, info := range shows {
		g.playPublicFireworks(g.fireworks.config.SceneID, info)
	}
}

func (g *Game) playPublicFireworks(sceneID uint32, info *proto.FireworksInfo) {
	scene := g.getWordInfo().getAllSceneInfo()[sceneID]
	if scene == nil {
		return
	}
	for _, channel := range scene.allChannel {
		if channel.channelType == model.ChannelTypePublic {
			channel.notify(&proto.FireworksStartNotice{Status: 1, FireworksInfo: info})
		}
	}
}
