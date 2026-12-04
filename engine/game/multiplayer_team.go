package game

import (
	"crypto/rand"
	"encoding/binary"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

type multiplayerState struct {
	teams      map[uint32]*miniTeam
	membership map[uint32]uint32
	view       atomic.Value
}
type miniTeam struct {
	ID, Leader, Scene, Channel uint32
	Name                       string
	Mode                       *proto.MPGameModeInfo
	Members                    map[uint32]uint32
	Ready                      map[uint32]bool
	Invites, Kicked            map[uint32]int64
	Beacon                     *proto.MPBeacon
	Room                       *miniRoom
}
type mpBeaconSnapshot map[[2]uint32][]*proto.MPBeacon

func newMultiplayerState() *multiplayerState {
	v := &multiplayerState{teams: map[uint32]*miniTeam{}, membership: map[uint32]uint32{}}
	v.view.Store(mpBeaconSnapshot{})
	return v
}
func (g *Game) mpState() *multiplayerState {
	if g.mp == nil {
		g.mp = newMultiplayerState()
	}
	return g.mp
}
func (g *Game) mpTeam(s *model.Player) *miniTeam {
	m := g.mpState()
	return m.teams[m.membership[s.UserId]]
}
func mpName(s string) bool {
	return strings.TrimSpace(s) != "" && len([]rune(s)) <= 20 && !strings.ContainsFunc(s, unicode.IsControl)
}

// Preserve the client's packed coordinates. Their decimal mode is not a
// universally proven metre scale, so availability is bounded by actual shared
// scene/channel membership rather than a guessed server distance conversion.
func mpVector(v *proto.Vector3) bool {
	return v != nil && v.DecimalPlaces <= 9 && math.Abs(float64(v.X)) < 1<<30 && math.Abs(float64(v.Y)) < 1<<30 && math.Abs(float64(v.Z)) < 1<<30
}
func (g *Game) mpLocation(s *model.Player) (uint32, uint32, *proto.Vector3) {
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.CurScene == nil || sp.channelInfo == nil || !s.Online || s.NetFreeze {
		return 0, 0, nil
	}
	if _, ok := sp.CurScene.(*model.ScenePlayerInfo); !ok {
		return 0, 0, nil
	}
	return sp.CurScene.GetSceneId(), sp.channelInfo.ChannelId, sp.CurScene.GetPos()
}
func (g *Game) mpSame(s *model.Player, t *miniTeam) bool {
	scene, channel, _ := g.mpLocation(s)
	return scene != 0 && scene == t.Scene && channel == t.Channel
}
func mpMode(mode, sub uint32) (*proto.MPGameModeInfo, bool) {
	c := gdconf.GetMultiplayer()
	if c == nil || !gdconf.MultiplayerGlobalsSupported() {
		return nil, false
	}
	v, ok := c.Modes[mode][sub]
	return &proto.MPGameModeInfo{ModeId: mode, SubModeId: sub, GameMode: proto.EMultiplayerPlayMode(v.NewPlayMode)}, ok
}
func mpCharacter(p *model.Player, id uint32) *proto.MPPlayerInfo {
	c := p.GetCharacterModel().GetCharacterInfo(id)
	if c == nil || c.CharacterId != id || gdconf.GetCharacterAll(id) == nil {
		return nil
	}
	return &proto.MPPlayerInfo{Character: c.Character()}
}
func (g *Game) mpMembers(t *miniTeam) *proto.MPTeamMembers {
	v := &proto.MPTeamMembers{Leader: t.Leader, Members: map[uint32]*proto.MPPlayer{}}
	for id, cid := range t.Members {
		p := g.GetUser(id)
		if p == nil {
			continue
		}
		row := &proto.MPPlayer{PlayerId: id, PlayerInfo: mpCharacter(p, cid)}
		if b, ok := db.GetGameBasic(id); ok {
			row.PlayerBrief = g.PlayerBriefInfo(b)
		}
		v.Members[id] = row
	}
	return v
}
func (g *Game) mpDetail(t *miniTeam) *proto.MPTeamDetail {
	if t == nil {
		return nil
	}
	cfg := gdconf.GetMultiplayer().Modes[t.Mode.ModeId][t.Mode.SubModeId]
	return &proto.MPTeamDetail{Base: &proto.MPTeamBase{ModeInfo: pb.Clone(t.Mode).(*proto.MPGameModeInfo), TeamId: t.ID, TeamName: t.Name, CurrentMembers: uint32(len(t.Members)), MaxMembers: cfg.PlayerMax}, Members: g.mpMembers(t)}
}
func (g *Game) mpBroadcast(t *miniTeam, msg pb.Message) {
	for id := range t.Members {
		if p := g.GetUser(id); p != nil && p.Online && !p.NetFreeze {
			g.send(p, 0, msg)
		}
	}
}
func (g *Game) mpCanStart(t *miniTeam) bool {
	c := gdconf.GetMultiplayer()
	if c == nil || t.Beacon == nil || t.Beacon.Status != proto.MPBeaconStatus_MPBeaconStatus_Placed && t.Beacon.Status != proto.MPBeaconStatus_MPBeaconStatus_CallingIn || t.Room != nil && !t.Room.Settled {
		return false
	}
	v := c.Modes[t.Mode.ModeId][t.Mode.SubModeId]
	if uint32(len(t.Members)) < v.PlayerMin || uint32(len(t.Members)) > v.PlayerMax {
		return false
	}
	for id := range t.Members {
		p := g.GetUser(id)
		if p == nil || !g.mpSame(p, t) || !t.Ready[id] {
			return false
		}
	}
	return true
}
func (g *Game) mpPublish() {
	m := g.mpState()
	v := mpBeaconSnapshot{}
	for _, t := range m.teams {
		if t.Beacon == nil || t.Beacon.Status == 0 {
			continue
		}
		b := pb.Clone(t.Beacon).(*proto.MPBeacon)
		b.OwnerId = t.Leader
		b.Name = t.Name
		b.SceneId = t.Scene
		if p := g.GetUser(t.Leader); p != nil {
			if sp := g.getWordInfo().getScenePlayer(p); sp != nil && sp.channelInfo != nil {
				b.ChannelLabel = sp.channelInfo.ChannelLabel
			}
		}
		b.ModeInfo = pb.Clone(t.Mode).(*proto.MPGameModeInfo)
		b.Members = map[uint32]bool{}
		for id := range t.Members {
			b.Members[id] = t.Ready[id]
		}
		b.CanStart = g.mpCanStart(t)
		t.Beacon = b
		k := [2]uint32{t.Scene, t.Channel}
		v[k] = append(v[k], pb.Clone(b).(*proto.MPBeacon))
	}
	m.view.Store(v)
	for _, p := range g.userMap {
		scene, channel, _ := g.mpLocation(p)
		if scene == 0 {
			continue
		}
		notice := &proto.SceneMPBeaconNotice{Status: 1, Beacons: map[uint32]*proto.MPBeacon{}}
		for _, b := range v[[2]uint32{scene, channel}] {
			notice.Beacons[b.OwnerId] = pb.Clone(b).(*proto.MPBeacon)
		}
		g.send(p, 0, notice)
	}
}

// Channel readers use a frozen publication, never the game loop's mutable maps.
func (g *Game) mpBeaconsFor(scene, channel uint32) []*proto.MPBeacon {
	if g == nil || g.mp == nil {
		return nil
	}
	v, _ := g.mp.view.Load().(mpBeaconSnapshot)
	out := []*proto.MPBeacon{}
	for _, b := range v[[2]uint32{scene, channel}] {
		out = append(out, pb.Clone(b).(*proto.MPBeacon))
	}
	return out
}
func (g *Game) mpChanged(t *miniTeam) {
	g.mpBroadcast(t, &proto.MPTeamMemberNotice{Status: 1, TeamId: t.ID, Members: g.mpMembers(t)})
	g.mpPublish()
	if t.Beacon != nil {
		g.mpBroadcast(t, &proto.MPTeamBeaconNotice{Status: 1, TeamId: t.ID, Beacon: t.Beacon})
		g.mpBroadcast(t, &proto.MPBeaconCanStartNotice{Status: 1, TeamId: t.ID, CanStart: g.mpCanStart(t)})
	}
}
func (g *Game) mpLogin(p *model.Player) {
	g.ensureMPCoins(p, time.Now())
	t := g.mpTeam(p)
	if t == nil {
		g.mpClearTool(p)
		// The original client unconditionally calls CreateTeam(MpTeam). A
		// successful empty notice allocates an empty client team before its
		// null-detail error, so the next create button sends ModeChange.
		// No-team is the normal fresh model state, not an empty team notice.
		return
	}
	g.send(p, 0, &proto.PlayerMPGameNotice{Status: 1, MpTeam: g.mpDetail(t), MpRoom: g.mpRoomInfo(t, p.UserId), Beacon: t.Beacon})
}

func (g *Game) MPTeamCreate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamCreateReq)
	rsp := &proto.MPTeamCreateRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	if g.mpTeam(s) != nil || !mpName(req.TeamName) || mpCharacter(s, req.CharacterId) == nil {
		return
	}
	mode, ok := mpMode(req.ModeId, req.SubModeId)
	if !ok {
		return
	}
	scene, channel, _ := g.mpLocation(s)
	if scene == 0 {
		return
	}
	m := g.mpState()
	if len(m.teams) >= 4096 {
		return
	}
	var buf [4]byte
	var id uint32
	for id == 0 || m.teams[id] != nil {
		if _, e := rand.Read(buf[:]); e != nil {
			return
		}
		id = binary.LittleEndian.Uint32(buf[:])
	}
	t := &miniTeam{ID: id, Leader: s.UserId, Name: req.TeamName, Scene: scene, Channel: channel, Mode: mode, Members: map[uint32]uint32{s.UserId: req.CharacterId}, Ready: map[uint32]bool{}, Invites: map[uint32]int64{}, Kicked: map[uint32]int64{}}
	m.teams[id] = t
	m.membership[s.UserId] = id
	rsp.Status = 1
	rsp.TeamDetail = g.mpDetail(t)
	g.mpChanged(t)
}
func (g *Game) MPTeamInfo(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamInfoReq)
	rsp := &proto.MPTeamInfoRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	t := g.mpState().teams[req.TeamId]
	if t != nil && (t.Members[s.UserId] != 0 || g.mpSame(s, t)) {
		rsp.Status = 1
		rsp.TeamDetail = g.mpDetail(t)
	}
}
func (g *Game) MPTeamInvite(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamInviteReq)
	rsp := &proto.MPTeamInviteRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	t := g.mpTeam(s)
	p := g.GetUser(g.resolvePlayerLabel(req.TargetId))
	if t == nil || t.Leader != s.UserId || t.Room != nil && !t.Room.Settled || p == nil || g.mpTeam(p) != nil || !g.mpSame(p, t) || len(t.Invites) > 1024 {
		return
	}
	t.Invites[p.UserId] = time.Now().Add(2 * time.Minute).UnixMilli()
	g.send(p, 0, &proto.MPTeamInviteNotice{Status: 1, Inviter: s.UserId, TeamBase: g.mpDetail(t).Base})
	rsp.Status = 1
}
func (g *Game) MPTeamJoin(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamJoinReq)
	rsp := &proto.MPTeamJoinRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	t := g.mpState().teams[req.TeamId]
	if t == nil || g.mpTeam(s) != nil || mpCharacter(s, req.CharacterId) == nil || !g.mpSame(s, t) || t.Room != nil && !t.Room.Settled || time.Now().UnixMilli() < t.Kicked[s.UserId] {
		return
	}
	c := gdconf.GetMultiplayer().Modes[t.Mode.ModeId][t.Mode.SubModeId]
	if uint32(len(t.Members)) >= c.PlayerMax {
		return
	}
	invited := t.Invites[s.UserId] > time.Now().UnixMilli()
	if !invited && (t.Beacon == nil || t.Beacon.Status == 0) {
		return
	}
	t.Members[s.UserId] = req.CharacterId
	t.Ready[s.UserId] = false
	delete(t.Invites, s.UserId)
	g.mpState().membership[s.UserId] = t.ID
	rsp.Status = 1
	rsp.TeamDetail = g.mpDetail(t)
	g.mpChanged(t)
}
func (g *Game) mpRemove(id uint32, kick bool) {
	g.mpClearTool(g.GetUser(id))
	m := g.mpState()
	t := m.teams[m.membership[id]]
	if t == nil {
		return
	}
	if t.Room != nil && !t.Room.Settled {
		t.Room.Abandoned[id] = true
		t.Room.Exited[id] = true
	}
	delete(t.Members, id)
	delete(t.Ready, id)
	delete(m.membership, id)
	// QuitRsp, PlayerKickedNotice and DismissNotice each have the native
	// model Clear consumer. Do not synthesize an invalid empty team notice.
	if kick {
		t.Kicked[id] = time.Now().Add(time.Duration(model.GiftGlobalLimit("TeamKickRejoinCD", 15120)) * time.Second).UnixMilli()
		if p := g.GetUser(id); p != nil {
			g.send(p, 0, &proto.MPTeamPlayerKickedNotice{Status: 1, TeamId: t.ID})
		}
	}
	if len(t.Members) == 0 {
		if t.Room == nil || t.Room.Settled {
			delete(m.teams, t.ID)
		}
		g.mpPublish()
		return
	}
	if t.Leader == id {
		ids := []uint32{}
		for uid := range t.Members {
			ids = append(ids, uid)
		}
		slices.Sort(ids)
		t.Leader = ids[0]
		if t.Room != nil && !t.Room.Settled {
			t.Room.Host = t.Leader
			if p := g.GetUser(t.Leader); p != nil {
				g.send(p, 0, &proto.MPRoomAssignHostNotice{Status: 1, RoomId: t.ID})
			}
		}
	}
	g.mpBroadcast(t, &proto.MPPlayRoomExitNotice{Status: 1, TeamId: t.ID, PlayerId: id})
	g.mpChanged(t)
}
func (g *Game) MPTeamQuit(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.MPTeamQuitRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if t := g.mpTeam(s); t != nil {
		rsp.TeamId = t.ID
		g.mpRemove(s.UserId, false)
		rsp.Status = 1
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) MPTeamKickMember(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamKickMemberReq)
	rsp := &proto.MPTeamKickMemberRsp{Status: proto.StatusCode_StatusCode_BadReq, TargetId: req.TargetId}
	if t := g.mpTeam(s); t != nil && t.Leader == s.UserId && req.TargetId != s.UserId && t.Members[req.TargetId] != 0 && (t.Room == nil || t.Room.Settled) {
		g.mpRemove(req.TargetId, true)
		rsp.Status = 1
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) MPTeamDismiss(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.MPTeamDismissRsp{Status: proto.StatusCode_StatusCode_BadReq}
	t := g.mpTeam(s)
	if t != nil && t.Leader == s.UserId && (t.Room == nil || t.Room.Settled) {
		g.mpBroadcast(t, &proto.MPTeamDismissNotice{Status: 1, TeamId: t.ID})
		for id := range t.Members {
			delete(g.mpState().membership, id)
		}
		delete(g.mpState().teams, t.ID)
		g.mpPublish()
		rsp.Status = 1
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) MPTeamRename(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamRenameReq)
	rsp := &proto.MPTeamRenameRsp{Status: proto.StatusCode_StatusCode_BadReq, NewName: req.NewName}
	if t := g.mpTeam(s); t != nil && t.Leader == s.UserId && mpName(req.NewName) {
		t.Name = req.NewName
		rsp.TeamId = t.ID
		rsp.Status = 1
		g.mpBroadcast(t, &proto.MPTeamRenameNotice{Status: 1, TeamId: t.ID, TeamName: t.Name})
		g.mpPublish()
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) MPTeamGameModeChange(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPTeamGameModeChangeReq)
	rsp := &proto.MPTeamGameModeChangeRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if t := g.mpTeam(s); t != nil && t.Leader == s.UserId && (t.Room == nil || t.Room.Settled) {
		if mode, ok := mpMode(req.ModeId, req.SubModeId); ok {
			t.Mode = mode
			clear(t.Ready)
			rsp.Status = 1
			rsp.TeamId = t.ID
			rsp.GameMode = mode
			g.mpBroadcast(t, &proto.MPTeamGameModeChangeNotice{Status: 1, TeamId: t.ID, GameMode: mode})
			g.mpChanged(t)
		}
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) MPSwapCharacter(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPSwapCharacterReq)
	rsp := &proto.MPSwapCharacterRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if t := g.mpTeam(s); t != nil && (t.Room == nil || t.Room.Settled) {
		if c := mpCharacter(s, req.CharacterId); c != nil {
			t.Members[s.UserId] = req.CharacterId
			t.Ready[s.UserId] = false
			rsp.Status = 1
			rsp.NewInfo = c
			g.mpChanged(t)
		}
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) MPBeaconAction(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPBeaconActionReq)
	rsp := &proto.MPBeaconActionRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		prior, ok := old.(*proto.MPBeaconActionRsp)
		team := g.mpTeam(s)
		if !ok || team == nil || prior.TeamId != team.ID {
			g.send(s, msg.PacketId, rsp)
			return
		}
		g.send(s, msg.PacketId, prior)
		// A delayed successful move reply must not leave the client carrying a
		// beacon which has since been placed. Publish the current state last.
		g.mpChanged(team)
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	t := g.mpTeam(s)
	if t == nil || t.Leader != s.UserId || !g.mpSame(s, t) || t.Room != nil && !t.Room.Settled {
		return
	}
	if req.Action == 3 {
		t.Beacon = nil
		clear(t.Ready)
	} else if req.Action == 2 {
		// The real PickUp helper sends MOVE without position/rotation. Moving
		// an existing beacon keeps its last landing position; the first pickup
		// starts at the authoritative leader scene position, never client input.
		if (req.Position != nil || req.Rotation != nil) && (!mpVector(req.Position) || !mpVector(req.Rotation)) {
			return
		}
		if t.Beacon == nil {
			sp := g.getWordInfo().getScenePlayer(s)
			if sp == nil || sp.CurScene == nil || !mpVector(sp.CurScene.GetPos()) || !mpVector(sp.CurScene.GetRot()) {
				return
			}
			t.Beacon = &proto.MPBeacon{Position: model.CopyVector3(sp.CurScene.GetPos()), Rotation: model.CopyVector3(sp.CurScene.GetRot())}
		}
		t.Beacon.Status = proto.MPBeaconStatus_MPBeaconStatus_Moving
		clear(t.Ready)
	} else if req.Action == 1 {
		if !mpVector(req.Position) || !mpVector(req.Rotation) {
			return
		}
		if t.Beacon == nil {
			t.Beacon = &proto.MPBeacon{}
		}
		t.Beacon.Position = pb.Clone(req.Position).(*proto.Vector3)
		t.Beacon.Rotation = pb.Clone(req.Rotation).(*proto.Vector3)
		t.Beacon.Status = proto.MPBeaconStatus_MPBeaconStatus_Placed
		clear(t.Ready)
	} else if req.Action == 4 {
		if t.Beacon == nil || t.Beacon.Status != proto.MPBeaconStatus_MPBeaconStatus_Placed && t.Beacon.Status != proto.MPBeaconStatus_MPBeaconStatus_CallingIn {
			return
		}
		t.Beacon.Status = proto.MPBeaconStatus_MPBeaconStatus_CallingIn
	} else {
		return
	}
	rsp.Status = 1
	rsp.TeamId = t.ID
	g.mpChanged(t)
	rsp.Beacon = t.Beacon
}
func (g *Game) MPBeaconPlayerReady(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.MPBeaconPlayerReadyReq)
	rsp := &proto.MPBeaconPlayerReadyRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if t := g.mpTeam(s); t != nil && t.ID == req.TeamId && g.mpSame(s, t) && t.Beacon != nil && (t.Room == nil || t.Room.Settled) {
		if !req.IsReady || mpVector(t.Beacon.Position) && (t.Beacon.Status == proto.MPBeaconStatus_MPBeaconStatus_Placed || t.Beacon.Status == proto.MPBeaconStatus_MPBeaconStatus_CallingIn) {
			t.Ready[s.UserId] = req.IsReady
			rsp.Status = 1
			g.mpChanged(t)
		}
	}
	g.send(s, msg.PacketId, rsp)
}
