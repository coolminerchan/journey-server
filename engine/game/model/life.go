package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/proto"
)

// Return the whole observed snapshot, including zero values and rewarded IDs.
// A response is cloned so callers cannot mutate the persisted evidence.
func (s *Player) GetLifeInfo(kind proto.LifeType) *proto.GetLifeInfoRsp {
	if s.Progress != nil {
		if saved := s.Progress.Life[uint32(kind)]; saved != nil {
			return pb.Clone(saved).(*proto.GetLifeInfoRsp)
		}
	}
	return &proto.GetLifeInfoRsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		LifeBaseInfo: &proto.LifeBaseInfo{LifeType: kind, Level: 1},
		LifeSkill:    &proto.LifeSkill{LifeType: kind},
		LifeAchieve:  &proto.LifeAchieve{LifeType: kind},
	}
}
