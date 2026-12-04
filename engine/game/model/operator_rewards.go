package model

import (
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Apply inventory changes and the associated external receipt in one commit.
func (s *Player) OperatorRewards(rewards []gdconf.ActivityReward, commit func(before, after []byte) error) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	rows, e := db.ReadAtomicPlayerSnapshots(s.UserId)
	if e != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	base := rows[s.UserId]
	return s.rewardSnapshotWithCommit(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return p.ActivityTransaction(nil, rewards, nil)
	}, false, func(live, result []byte) error {
		after, e := mergeKnownPlayerDelta(base, live, result)
		if e != nil {
			return e
		}
		return commit(base, after)
	})
}
