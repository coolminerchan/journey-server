package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Notices are changes, not a replay of every imported completed achievement.
// Full snapshots are still returned by the explicit life-info queries.
func LifeProgressDelta(before, after *proto.GetLifeInfoRsp) *proto.LifeAchieve {
	if after == nil || after.LifeAchieve == nil {
		return nil
	}
	previous := map[uint32]uint64{}
	rewarded := map[uint32]bool{}
	if before != nil {
		for _, record := range before.GetLifeAchieve().GetLifeAchieve_() {
			previous[record.AchieveId] = record.Count
		}
	}
	for _, id := range after.LifeAchieve.RewardedLifeAchieveIdLst {
		rewarded[id] = true
	}
	delta := &proto.LifeAchieve{LifeType: after.LifeAchieve.LifeType, RewardedLifeAchieveIdLst: append([]uint32{}, after.LifeAchieve.RewardedLifeAchieveIdLst...)}
	for _, record := range after.LifeAchieve.LifeAchieve_ {
		old := previous[record.AchieveId]
		rule := gdconf.GetAchieveConfigure(record.AchieveId)
		if record.Count <= old || rewarded[record.AchieveId] || rule != nil && rule.CountParam > 0 && old >= uint64(rule.CountParam) {
			continue
		}
		delta.LifeAchieve_ = append(delta.LifeAchieve_, pb.Clone(record).(*proto.Achieve))
	}
	if len(delta.LifeAchieve_) == 0 {
		return nil
	}
	return delta
}
