package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"gucooing/lolo/db"
	"gucooing/lolo/protocol/proto"
	"math"
	"reflect"
	"sort"
	"time"
)

// Apply only changes between the known schema before and after the operation.
// Unknown fields (including nested inventory fields) stay in their original raw
// form rather than being erased when an offline recipient is loaded.
func mergeKnownPlayerDelta(stored, before, after []byte) ([]byte, error) {
	if bytes.Equal(before, after) {
		return append([]byte{}, stored...), nil
	}
	var oldKnown, newKnown, raw map[string]json.RawMessage
	if json.Unmarshal(before, &oldKnown) != nil || json.Unmarshal(after, &newKnown) != nil || json.Unmarshal(stored, &raw) != nil || oldKnown == nil || newKnown == nil || raw == nil {
		return append([]byte{}, after...), nil
	}
	keys := map[string]bool{}
	for k := range oldKnown {
		keys[k] = true
	}
	for k := range newKnown {
		keys[k] = true
	}
	for k := range keys {
		a, aok := oldKnown[k]
		b, bok := newKnown[k]
		if aok == bok && bytes.Equal(a, b) {
			continue
		}
		if !bok {
			delete(raw, k)
			continue
		}
		if original, ok := raw[k]; ok && aok {
			v, e := mergeKnownPlayerDelta(original, a, b)
			if e != nil {
				return nil, e
			}
			raw[k] = v
		} else {
			raw[k] = append([]byte{}, b...)
		}
	}
	names := make([]string, 0, len(raw))
	for k := range raw {
		names = append(names, k)
	}
	sort.Strings(names)
	var out bytes.Buffer
	out.WriteByte('{')
	for i, k := range names {
		if i > 0 {
			out.WriteByte(',')
		}
		key, _ := json.Marshal(k)
		out.Write(key)
		out.WriteByte(':')
		out.Write(raw[k])
	}
	out.WriteByte('}')
	if !json.Valid(out.Bytes()) {
		return nil, errors.New("invalid merged player snapshot")
	}
	return out.Bytes(), nil
}

// Both players are owned by the game loop. All costs, grants and shared receipts
// publish only after the two durable snapshots commit in one SQL transaction.
func (s *Player) AtomicPlayerPair(other *Player, change func(*Player, *Player) proto.StatusCode) proto.StatusCode {
	return AtomicPlayers([]*Player{s, other}, func(p []*Player) proto.StatusCode { return change(p[0], p[1]) })
}

// A match can settle all participants together. A failed member write publishes
// neither rewards nor receipts for any member; retry uses the same room key.
func AtomicPlayers(players []*Player, change func([]*Player) proto.StatusCode) proto.StatusCode {
	if len(players) < 1 || len(players) > 16 {
		return proto.StatusCode_StatusCode_BadReq
	}
	ids := []uint32{}
	seen := map[uint32]bool{}
	for _, p := range players {
		if p == nil || p.UserId == 0 || seen[p.UserId] {
			return proto.StatusCode_StatusCode_BadReq
		}
		seen[p.UserId] = true
		ids = append(ids, p.UserId)
	}
	stored, e := db.ReadAtomicPlayerSnapshots(ids...)
	if e != nil {
		return proto.StatusCode_StatusCode_SysErr
	}
	originals := map[uint32]*Player{}
	shadows := []*Player{}
	for _, p := range players {
		v := &Player{UserId: p.UserId}
		if json.Unmarshal(stored[p.UserId], v) != nil {
			return proto.StatusCode_StatusCode_SysErr
		}
		if v.UserId != p.UserId || v.SharedRevision != p.SharedRevision || v.MailClaimRevision != p.MailClaimRevision {
			return proto.StatusCode_StatusCode_BadReq
		}
		originals[p.UserId] = v
		_, q, code := p.prepareRewardShadow()
		if code != 1 {
			return code
		}
		shadows = append(shadows, q)
	}
	if code := change(shadows); code != 1 {
		return code
	}
	updates := []db.PlayerSnapshotChange{}
	for _, p := range shadows {
		if p.SharedRevision == math.MaxUint64 {
			return proto.StatusCode_StatusCode_SysErr
		}
		p.SharedRevision++
		if p.VitalityRecovery != nil {
			p.CheckpointVitalityClockAt(time.Now())
		}
		before, e := json.Marshal(originals[p.UserId])
		if e != nil {
			return proto.StatusCode_StatusCode_SysErr
		}
		after, e := json.Marshal(p)
		if e != nil {
			return proto.StatusCode_StatusCode_SysErr
		}
		merged, e := mergeKnownPlayerDelta(stored[p.UserId], before, after)
		if e != nil {
			return proto.StatusCode_StatusCode_SysErr
		}
		update := db.PlayerSnapshotChange{UserID: p.UserId, Before: stored[p.UserId], After: merged}
		if !reflect.DeepEqual(originals[p.UserId].GameplayLevel, p.GameplayLevel) && p.GameplayLevel != nil {
			update.Level = &p.GameplayLevel.Level
			update.Exp = &p.GameplayLevel.Exp
		}
		updates = append(updates, update)
	}
	if e = db.CommitAtomicPlayerSnapshots(updates); e != nil {
		return proto.StatusCode_StatusCode_SysErr
	}
	for i, p := range players {
		p.publishRewardShadow(shadows[i])
	}
	return 1
}
