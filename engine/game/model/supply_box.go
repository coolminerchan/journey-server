package model

import (
	"gucooing/lolo/protocol/proto"
	"time"
)

// ClaimSupplyBox commits the cooldown with the inventory transaction. Both are
// saved in the same Player snapshot, so reconnects and restarts cannot reset it.
func (s *Player) ClaimSupplyBox(now time.Time, interval time.Duration, rewards []LifeBalance) (*proto.SupplyBoxRewardRsp, []*proto.ItemDetail) {
	rsp := &proto.SupplyBoxRewardRsp{Status: proto.StatusCode_StatusCode_CfgNotFound, NextRewardTime: s.SupplyBoxNextRewardTime}
	if now.Unix() < s.SupplyBoxNextRewardTime {
		rsp.Status = proto.StatusCode_StatusCode_RepeatGetReward
		return rsp, nil
	}
	if interval < time.Minute || interval > 24*time.Hour || len(rewards) == 0 {
		return rsp, nil
	}
	next := now.Add(interval).Unix()
	granted, changed, status := s.LifeTransaction(nil, rewards, func() { s.SupplyBoxNextRewardTime = next })
	rsp.Items = granted
	rsp.Status = status
	rsp.NextRewardTime = s.SupplyBoxNextRewardTime
	return rsp, changed
}
