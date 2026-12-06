package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type crewRequest struct {
	Action   string       `json:"action"`
	Target   uint32       `json:"target,omitempty"`
	Text     string       `json:"text,omitempty"`
	At       int64        `json:"at,omitempty"`
	Seconds  int          `json:"seconds,omitempty"`
	Point    [3]int32     `json:"point,omitempty"`
	Keys     []uint32     `json:"keys,omitempty"`
	Props    []studioProp `json:"props,omitempty"`
	Revision uint64       `json:"revision,omitempty"`
	ID       uint64       `json:"id,omitempty"`
}
type crewMember struct {
	Ready bool   `json:"ready"`
	Mark  string `json:"mark"`
	Ack   uint64 `json:"ack"`
}
type crewGrant struct {
	Owner, Partner uint32
	Keys           []uint32
	Transfer       bool
	Until          int64
}
type crewCue struct {
	ID   uint64
	Text string
	At   int64
}
type studioCrew struct {
	Name         string
	Leader       uint32
	Members      map[uint32]*crewMember
	Marks        map[string][3]int32
	Scene        string
	Shot         string
	Take         int
	Start        int64
	Sequence     uint64
	Cues         []crewCue
	Reservations int64
	Grants       map[uint32]*crewGrant
}
type crewBrief struct {
	Leader  uint32
	Name    string
	Members int
	Booking int64
}

func (c *ChannelInfo) crewOf(id uint32) *studioCrew {
	for _, t := range c.crews {
		if t.Members[id] != nil {
			return t
		}
	}
	return nil
}
func (c *ChannelInfo) exitCrew(uid uint32) {
	t := c.crewOf(uid)
	if t == nil {
		return
	}
	if t.Leader == uid {
		delete(c.crews, uid)
		return
	}
	delete(t.Members, uid)
	for owner, g := range t.Grants {
		if owner == uid || g.Partner == uid {
			delete(t.Grants, owner)
		}
	}
}
func studioRows(s *studioSet) []studioProp {
	rows := []studioProp{}
	if s != nil {
		for _, v := range s.objects {
			rows = append(rows, v.data)
		}
	}
	slices.SortFunc(rows, func(a, b studioProp) int {
		if a.Key < b.Key {
			return -1
		}
		if a.Key > b.Key {
			return 1
		}
		return 0
	})
	return rows
}
func (c *ChannelInfo) crewCommand(uid uint32, q *crewRequest, now time.Time) (any, error) {
	if q == nil {
		return nil, errors.New("缺少片场指令")
	}
	text := strings.TrimSpace(q.Text)
	if utf8.RuneCountInString(text) > 96 || strings.ContainsAny(text, "\r\n\x00") {
		return nil, errors.New("文字最多 96 字，请使用单行")
	}
	t := c.crewOf(uid)
	deny := errors.New("没有这项片场操作权限，或选择已过期")
	if q.Action == "create" {
		if t != nil || text == "" || len(c.crews) >= 32 {
			return nil, deny
		}
		if c.crews == nil {
			c.crews = map[uint32]*studioCrew{}
		}
		t = &studioCrew{Name: text, Leader: uid, Members: map[uint32]*crewMember{uid: {}}, Marks: map[string][3]int32{}, Grants: map[uint32]*crewGrant{}, Take: 1}
		c.crews[uid] = t
	} else if q.Action == "join" {
		team := c.crews[q.Target]
		if t != nil || team == nil || len(team.Members) >= 32 {
			return nil, deny
		}
		team.Members[uid] = &crewMember{}
		t = team
	} else if q.Action == "leave" {
		c.exitCrew(uid)
		t = nil
	} else if q.Action != "list" {
		if t == nil {
			return nil, deny
		}
		m := t.Members[uid]
		switch q.Action {
		case "ready":
			m.Ready = !m.Ready
		case "place":
			if uid != t.Leader || text == "" || len(t.Marks) >= 32 {
				return nil, deny
			}
			for _, v := range q.Point {
				if v < -10000000 || v > 10000000 {
					return nil, deny
				}
			}
			t.Marks[text] = q.Point
		case "claim":
			if text != "" {
				if _, ok := t.Marks[text]; !ok {
					return nil, deny
				}
				for id, other := range t.Members {
					if id != uid && other.Mark == text {
						return nil, errors.New("该站位已有人领取")
					}
				}
			}
			m.Mark = text
			m.Ready = false
		case "slate":
			v := strings.SplitN(text, "/", 2)
			if uid != t.Leader || len(v) != 2 {
				return nil, deny
			}
			t.Scene = v[0]
			t.Shot = v[1]
			t.Take = 1
		case "retake":
			if uid != t.Leader {
				return nil, deny
			}
			t.Take++
		case "countdown":
			if uid != t.Leader || q.Seconds < 3 || q.Seconds > 600 {
				return nil, deny
			}
			t.Start = now.UnixMilli() + int64(q.Seconds)*1000
		case "book":
			if uid != t.Leader || q.At < now.UnixMilli() || q.At > now.Add(7*24*time.Hour).UnixMilli() {
				return nil, deny
			}
			t.Reservations = q.At
		case "cue":
			if uid != t.Leader || text == "" || q.Seconds < 0 || q.Seconds > 7200 {
				return nil, deny
			}
			if len(t.Cues) >= 64 {
				return nil, errors.New("本场已有 64 条口令，请清理口令后再添加")
			}
			t.Sequence++
			t.Cues = append(t.Cues, crewCue{t.Sequence, text, now.UnixMilli() + int64(q.Seconds)*1000})
		case "reset_cues":
			if uid != t.Leader {
				return nil, deny
			}
			t.Cues = nil
		case "ack":
			found := false
			for _, cue := range t.Cues {
				if cue.ID == q.ID && cue.At <= now.UnixMilli() {
					found = true
					break
				}
			}
			if !found {
				return nil, deny
			}
			m.Ack = q.ID
		case "invite", "offer":
			set := c.studio[uid]
			if uid == q.Target || t.Members[q.Target] == nil || set == nil || len(q.Keys) == 0 || len(q.Keys) > 256 {
				return nil, deny
			}
			keys := slices.Clone(q.Keys)
			slices.Sort(keys)
			keys = slices.Compact(keys)
			for _, key := range keys {
				if _, ok := set.objects[key]; !ok {
					return nil, deny
				}
			}
			t.Grants[uid] = &crewGrant{Owner: uid, Partner: q.Target, Keys: keys, Transfer: q.Action == "offer"}
		case "revoke":
			delete(t.Grants, uid)
		case "lock", "edit", "accept":
			gr := t.Grants[q.Target]
			if gr == nil || gr.Partner != uid {
				return nil, deny
			}
			src := c.studio[gr.Owner]
			if src == nil {
				return nil, deny
			}
			for _, k := range gr.Keys {
				if _, ok := src.objects[k]; !ok {
					return nil, errors.New("授权道具已移除")
				}
			}
			if q.Action == "lock" {
				if gr.Transfer {
					return nil, deny
				}
				gr.Until = now.Add(time.Minute).UnixMilli()
				break
			}
			if src.rev != q.Revision {
				return nil, errors.New("道具已有修改，请刷新片场")
			}
			if q.Action == "accept" {
				if !gr.Transfer {
					return nil, deny
				}
				dst := c.studio[uid]
				if dst == nil {
					dst = &studioSet{objects: map[uint32]studioObject{}}
				}
				if len(dst.objects)+len(gr.Keys) > 256 {
					return nil, errors.New("接收后超过个人容量")
				}
				for _, key := range gr.Keys {
					o := src.objects[key]
					k := key
					for dst.objects[k].info != nil || k == 0 {
						k++
					}
					o.data.Key = k
					dst.objects[k] = o
					delete(src.objects, key)
				}
				dst.rev++
				src.rev++
				c.studio[uid] = dst
				delete(t.Grants, q.Target)
			} else {
				if gr.Transfer || gr.Until < now.UnixMilli() || len(q.Props) != len(gr.Keys) {
					return nil, deny
				}
				incoming := map[uint32]studioProp{}
				for _, p := range q.Props {
					if !slices.Contains(gr.Keys, p.Key) || src.objects[p.Key].data.Item != p.Item {
						return nil, deny
					}
					incoming[p.Key] = p
				}
				if len(incoming) != len(gr.Keys) {
					return nil, deny
				}
				rows := studioRows(src)
				for i, p := range rows {
					if change, ok := incoming[p.Key]; ok {
						rows[i] = change
					}
				}
				if err := c.replaceStudio(gr.Owner, src.rev, rows); err != nil {
					return nil, err
				}
				gr.Until = 0
			}
		default:
			return nil, deny
		}
	}
	briefs := []crewBrief{}
	for _, team := range c.crews {
		briefs = append(briefs, crewBrief{team.Leader, team.Name, len(team.Members), team.Reservations})
	}
	slices.SortFunc(briefs, func(a, b crewBrief) int { return int(a.Leader) - int(b.Leader) })
	result := map[string]any{"rooms": briefs, "uid": uid, "now": now.UnixMilli()}
	if t != nil {
		perms := []map[string]any{}
		for owner, gr := range t.Grants {
			if gr.Owner != uid && gr.Partner != uid {
				continue
			}
			if set := c.studio[owner]; set != nil {
				rows := []studioProp{}
				for _, k := range gr.Keys {
					if o, ok := set.objects[k]; ok {
						rows = append(rows, o.data)
					}
				}
				perms = append(perms, map[string]any{"owner": owner, "partner": gr.Partner, "transfer": gr.Transfer, "until": gr.Until, "revision": set.rev, "props": rows})
			}
		}
		result["team"] = map[string]any{"leader": t.Leader, "name": t.Name, "members": t.Members, "marks": t.Marks, "scene": t.Scene, "shot": t.Shot, "take": t.Take, "start": t.Start, "cues": t.Cues, "grants": perms}
	}
	// Snapshot on the game loop; HTTP encoding happens on a different goroutine.
	snapshot, err := json.Marshal(result)
	return json.RawMessage(snapshot), err
}
func (c *ChannelInfo) crewLockError(uid uint32, rows []studioProp, now int64) error {
	t := c.crewOf(uid)
	if t == nil {
		return nil
	}
	gr := t.Grants[uid]
	if gr == nil || gr.Until <= now {
		return nil
	}
	set := c.studio[uid]
	if set == nil {
		return nil
	}
	incoming := map[uint32]studioProp{}
	for _, p := range rows {
		incoming[p.Key] = p
	}
	for _, k := range gr.Keys {
		if o, ok := set.objects[k]; ok && incoming[k] != o.data {
			return fmt.Errorf("道具正在由 %d 编辑，约 %.0f 秒后解锁", gr.Partner, math.Ceil(float64(gr.Until-now)/1000))
		}
	}
	return nil
}
