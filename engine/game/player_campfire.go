package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"sort"
	"time"
)

func fireAlive(f *proto.CampFire, now time.Time) bool {
	c := gdconf.GetLifeUtilityConfig()
	return c != nil && f != nil && c.FireSeconds[f.ActionId] > 0 && now.Unix() < f.PlaceTime+c.FireSeconds[f.ActionId]
}

// Scene protocol coordinates use centimetres, as do the fixed scene tables.
func nearPosition(a, b *proto.Vector3, metres float64) bool {
	if a == nil || b == nil {
		return false
	}
	x, y, z := float64(a.X)-float64(b.X), float64(a.Y)-float64(b.Y), float64(a.Z)-float64(b.Z)
	return x*x+y*y+z*z <= metres*metres*10000
}
func (c *ChannelInfo) campFires(now time.Time) []*proto.CampFire {
	c.fireLock.RLock()
	defer c.fireLock.RUnlock()
	out := []*proto.CampFire{}
	for _, f := range c.fires {
		if fireAlive(f, now) {
			out = append(out, pb.Clone(f).(*proto.CampFire))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Id < out[j].Id })
	return out
}
func (c *ChannelInfo) expireCampFires(now time.Time) []uint32 {
	c.fireLock.Lock()
	defer c.fireLock.Unlock()
	out := []uint32{}
	for id, f := range c.fires {
		if !fireAlive(f, now) {
			delete(c.fires, id)
			out = append(out, id)
		}
	}
	return out
}
func (g *Game) nearCampFire(s *model.Player, now time.Time) bool {
	sp := g.getWordInfo().getScenePlayer(s)
	cfg := gdconf.GetLifeUtilityConfig()
	if cfg == nil || sp == nil || sp.CurScene == nil || sp.channelInfo == nil {
		return false
	}
	for _, f := range sp.channelInfo.campFires(now) {
		if nearPosition(sp.CurScene.GetPos(), f.Pos, cfg.FireRadius) {
			return true
		}
	}
	return false
}
func (g *Game) PlaceCampFire(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlaceCampFireReq)
	rsp := &proto.PlaceCampFireRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if old != nil {
			g.send(s, msg.PacketId, old)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	sp := g.getWordInfo().getScenePlayer(s)
	cfg := gdconf.GetLifeUtilityConfig()
	now := time.Now()
	if sp == nil || sp.channelInfo == nil || sp.CurScene == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return
	}
	if _, dungeon := sp.CurScene.(*model.SceneDungeon); dungeon {
		return
	}
	if cfg == nil || cfg.FireSeconds[req.ActionId] <= 0 || req.Pos == nil || req.Rot == nil || !nearPosition(sp.CurScene.GetPos(), req.Pos, 3) {
		return
	}
	c := sp.channelInfo
	func() {
		c.fireLock.Lock()
		defer c.fireLock.Unlock()
		if c.fires == nil {
			c.fires = map[uint32]*proto.CampFire{}
		}
		live := 0
		for _, f := range c.fires {
			if fireAlive(f, now) {
				live++
				if f.PlayerId == s.UserId || nearPosition(req.Pos, f.Pos, cfg.FireRadius) {
					rsp.Status = proto.StatusCode_StatusCode_CampFireTooClose
					return
				}
			}
		}
		if live >= 64 || c.nextFire == math.MaxUint32 {
			return
		}
		c.nextFire++
		fire := &proto.CampFire{Id: c.nextFire, PlayerId: s.UserId, ActionId: req.ActionId, Pos: pb.Clone(req.Pos).(*proto.Vector3), Rot: pb.Clone(req.Rot).(*proto.Vector3), PlaceTime: now.Unix()}
		c.fires[fire.Id] = fire
		rsp.Status = 1
		rsp.CampFire = pb.Clone(fire).(*proto.CampFire)
	}()
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		if item := cfg.InteractionItems[req.ActionId]; item != 0 {
			if stock := s.GetItemModel().GetItemBaseInfo(item); stock != nil && stock.Num > 0 {
				s.RecordActivityEvent(165, req.ActionId, 1)
			}
		}
		if c.game != nil || c.noticeChan != nil {
			c.notify(&proto.PlaceCampFireNotice{Status: 1, CampFires: []*proto.CampFire{rsp.CampFire}})
		}
	}
}
func (g *Game) RemoveCampFire(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.RemoveCampFireReq)
	rsp := &proto.RemoveCampFireRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if old, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if old != nil {
			g.send(s, msg.PacketId, old)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return
	}
	c := sp.channelInfo
	c.fireLock.Lock()
	f := c.fires[req.CampFireId]
	if f != nil && f.PlayerId == s.UserId {
		delete(c.fires, req.CampFireId)
		rsp.Status = 1
	}
	c.fireLock.Unlock()
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
		if c.game != nil || c.noticeChan != nil {
			c.notify(&proto.RemoveCampFireNotice{Status: 1, CampFireId: []uint32{req.CampFireId}})
		}
	}
}
