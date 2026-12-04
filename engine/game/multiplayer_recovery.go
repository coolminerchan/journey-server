package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) ensureMPCoins(s *model.Player, now time.Time) {
	if s == nil || !s.Online || s.NetFreeze || !gdconf.MultiplayerGlobalsSupported() {
		return
	}
	p := s.Multiplayer
	if p != nil && p.CoinClock > 0 && p.CoinDay == model.ActivityDay(now) && now.Unix()-p.CoinClock < 10800 {
		return
	}
	var changed []*proto.ItemDetail
	status := model.AtomicPlayers([]*model.Player{s}, func(players []*model.Player) proto.StatusCode {
		delta, code := players[0].MPRecoverCoins(now)
		changed = delta
		return code
	})
	if status == 1 {
		g.notifyCommittedRewards(s, changed)
	}
}

func (g *Game) mpClearTool(p *model.Player) {
	if p == nil || p.Character == nil {
		return
	}
	active := false
	for _, c := range p.Character.CharacterMap {
		if c != nil && c.MpGameWeapon != 0 {
			active = true
		}
	}
	if !active {
		return
	}
	// A disconnected session must never keep the gameplay equipment mode active,
	// even when its cleanup save needs retry. The retained tool itself is owned
	// inventory, and is reused; normal character presets are untouched.
	status := model.AtomicPlayers([]*model.Player{p}, func(players []*model.Player) proto.StatusCode { players[0].ClearMPWeapon(0); return 1 })
	if status != 1 {
		p.ClearMPWeapon(0)
	}
	if p.Online && !p.NetFreeze {
		g.send(p, 0, &proto.MPGameWeaponUpdateNotice{Status: 1})
	}
}
func (g *Game) mpShutdown() {
	for _, p := range g.userMap {
		p.ClearMPWeapon(0)
	}
}
