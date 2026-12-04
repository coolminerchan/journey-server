package alg

import "sync/atomic"

var gameIngressID atomic.Uint64

// An actual server receive-event identity, not a client spawn/anti-cheat token.
func NextGameIngressID() uint64 { return gameIngressID.Add(1) }
func (m *GameMsg) EnsureIngressID() uint64 {
	if m.IngressID == 0 {
		m.IngressID = NextGameIngressID()
	}
	return m.IngressID
}
