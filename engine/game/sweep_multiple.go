package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
	"time"
)

func sweepMultiple(s *model.Player, id uint32) uint32 {
	if s.Dungeon != nil {
		if n := s.Dungeon.SweepMultiple[id]; n >= 1 && n <= 3 {
			return n
		}
	}
	return 1
}
func dungeonMultiple(s *model.Player, params []*proto.CommonParam, values map[string]string) ([]*proto.CommonParam, proto.StatusCode) {
	bad := proto.StatusCode_StatusCode_BadReq
	if len(params) < 1 || len(params) > 2 || len(values) != 0 {
		return nil, bad
	}
	for _, p := range params {
		if p == nil || p.ParamType != 0 && p.ParamType != proto.CommonParamType_CommonParamType_Int || p.IntValue < 1 || p.IntValue > math.MaxUint32 || p.DoubleValue != 0 || p.FloatValue != 0 || p.StringValue != "" || p.BoolValue {
			return nil, bad
		}
	}
	id := uint32(params[0].IntValue)
	cfg := gdconf.GetDungeonConfigure(id)
	if cfg == nil || !cfg.IsCanSweep || cfg.NewMissionType != 7 {
		return nil, bad
	}
	out := []*proto.CommonParam{params[0]}
	n := sweepMultiple(s, id)
	if len(params) == 1 {
		return append(out, &proto.CommonParam{IntValue: int64(n)}), 1
	}
	desired := uint32(params[1].IntValue)
	if desired > 3 {
		return nil, bad
	}
	if n != desired {
		_, _, code := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			d := p.GetDungeonModel()
			if d.SweepMultiple == nil {
				d.SweepMultiple = map[uint32]uint32{}
			}
			d.SweepMultiple[id] = desired
			return nil, nil, 1
		})
		if code != 1 {
			return nil, code
		}
	}
	return append(out, params[1]), 1
}
func settleMaterialSweep(s *model.Player, cfg *excel.DungeonConfigure, scene uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	id := uint32(cfg.ID)
	info := s.GetDungeonModel().GetDungeonInScene(scene, id)
	if info.FinishTimes == 0 || info.FinishTimes == math.MaxUint32 {
		return nil, nil, proto.StatusCode_StatusCode_DungeonCantReward
	}
	multiple := sweepMultiple(s, id)
	var all []gdconf.GameplayReward
	for range multiple {
		specs, e := trainingRewardSpecs(cfg)
		if e != nil {
			reportRewardFailure("training sweep", e)
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		all = append(all, specs...)
	}
	stacks, gear, e := model.PrepareGameplayItems(all, rand.Int64N)
	if e != nil {
		reportRewardFailure("training sweep", e)
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	var costs map[uint32]int64
	if cfg.NewConsumptionMode != 0 {
		costs, e = dungeonFee(cfg)
		if e != nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		for item, n := range costs {
			if n <= 0 || n > math.MaxInt64/int64(multiple) {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			costs[item] = n * int64(multiple)
		}
	}
	return s.GameplayTransaction(costs, stacks, gear, func() { info.FinishTimes++; info.LastFinishTime = time.Now().Unix() })
}
