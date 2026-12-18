package game

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"gucooing/lolo/db"
)

// This optional private GUI bridge writes local session metadata only. It adds
// no listener and is disabled unless both launch-scoped variables are supplied.
const onlineStatusFileEnv = "MIAOMIAO_ONLINE_STATUS_FILE"
const onlineStatusSessionEnv = "MIAOMIAO_ONLINE_STATUS_SESSION"

var onlineStatusSessionPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type onlinePlayerRow struct {
	Platform    string `json:"platform,omitempty"`
	UID         uint32 `json:"uid"`
	LocalUserID uint32 `json:"local_user_id"`
	Name        string `json:"name"`
	SceneID     uint32 `json:"scene_id"`
	ChannelID   uint32 `json:"channel_id"`
}

type onlineStatusSample struct {
	Version     int               `json:"version"`
	Session     string            `json:"session"`
	PID         int               `json:"pid"`
	SampledAtMS int64             `json:"sampled_at_ms"`
	State       string            `json:"state"`
	Count       int               `json:"count"`
	Players     []onlinePlayerRow `json:"players"`
}

type onlineStatusPublisher struct {
	file, session string
	pending       chan onlineStatusSample
	stop, done    chan struct{}
	once          sync.Once
	resolveUID    func(uint32) (uint32, error)
}

func onlineStatusTarget(file, session string) (bool, error) {
	if file == "" && session == "" {
		return false, nil
	}
	if !filepath.IsAbs(file) || !onlineStatusSessionPattern.MatchString(session) ||
		filepath.Base(file) != "players.json" || filepath.Base(filepath.Dir(file)) != session {
		return false, errors.New("invalid local online status target")
	}
	parent, err := os.Lstat(filepath.Dir(file))
	if err != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 {
		return false, errors.New("online status directory is unavailable")
	}
	return true, nil
}

func onlineStatusFromEnvironment() (*onlineStatusPublisher, error) {
	file, session := os.Getenv(onlineStatusFileEnv), os.Getenv(onlineStatusSessionEnv)
	enabled, err := onlineStatusTarget(file, session)
	if err != nil || !enabled {
		return nil, err
	}
	return newOnlineStatusPublisher(file, session, func(localID uint32) (uint32, error) {
		u, err := db.GetOFUserByUserId(localID)
		if err != nil {
			return 0, err
		}
		return u.SdkUid, nil
	}), nil
}

func newOnlineStatusPublisher(file, session string, resolver func(uint32) (uint32, error)) *onlineStatusPublisher {
	p := &onlineStatusPublisher{file: file, session: session, resolveUID: resolver,
		pending: make(chan onlineStatusSample, 1), stop: make(chan struct{}), done: make(chan struct{})}
	go p.writeLoop()
	return p
}

// Called only by the game loop. Neither the writer nor GUI accesses live maps.
func (g *Game) onlineStatusSample(now time.Time) onlineStatusSample {
	rows := make([]onlinePlayerRow, 0)
	for _, player := range g.userMap {
		if player == nil || !player.Online || player.NetFreeze || player.Conn == nil || player.UserId == 0 {
			continue
		}
		row := onlinePlayerRow{LocalUserID: player.UserId, Name: player.NickName, Platform: player.JourneyPlatform}
		if g.wordInfo != nil {
			if scene := g.wordInfo.getScenePlayer(player); scene != nil {
				if scene.CurScene != nil {
					row.SceneID = scene.CurScene.GetSceneId()
				}
				row.ChannelID = scene.ChannelId
			}
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].LocalUserID < rows[j].LocalUserID })
	return onlineStatusSample{Version: 1, PID: os.Getpid(), SampledAtMS: now.UnixMilli(), State: "running", Count: len(rows), Players: rows}
}

func (p *onlineStatusPublisher) publish(sample onlineStatusSample) {
	if p == nil {
		return
	}
	// File IO and UID lookup never hold up gameplay. Replace a queued old sample.
	select {
	case p.pending <- sample:
		return
	default:
	}
	select {
	case <-p.pending:
	default:
	}
	select {
	case p.pending <- sample:
	default:
	}
}

func (p *onlineStatusPublisher) close() {
	if p != nil {
		p.once.Do(func() { close(p.stop) })
		<-p.done
	}
}

func (p *onlineStatusPublisher) writeLoop() {
	defer close(p.done)
	uids := make(map[uint32]uint32)
	for {
		select {
		case <-p.stop:
			return
		case sample := <-p.pending:
			sample.Session = p.session
			for i := range sample.Players {
				row := &sample.Players[i]
				uid := uids[row.LocalUserID]
				if uid == 0 {
					resolved, err := p.resolveUID(row.LocalUserID)
					if err == nil && resolved != 0 {
						uid = resolved
						uids[row.LocalUserID] = uid
					}
				}
				row.UID = uid // An unavailable mapping remains explicit, never the local ID.
			}
			body, err := json.Marshal(sample)
			if err != nil {
				continue
			}
			// Both paths stay in the launch-specific directory. A reader sees an
			// entire sample or an older sample, never a partially written JSON.
			tmp := p.file + ".tmp"
			if err := os.WriteFile(tmp, body, 0600); err != nil {
				continue
			}
			if err := os.Rename(tmp, p.file); err != nil {
				_ = os.Remove(tmp)
			}
		}
	}
}
