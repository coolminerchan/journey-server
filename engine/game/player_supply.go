package game

import (
	"gucooing/lolo/config"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
	"strconv"
	"time"
)

func (g *Game) SupplyBoxInfo(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.SupplyBoxInfoRsp{
		Status:         proto.StatusCode_StatusCode_Ok,
		NextRewardTime: s.SupplyBoxNextRewardTime,
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) SupplyBoxReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SupplyBoxRewardReq)
	if prior, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if prior != nil {
			g.send(s, msg.PacketId, prior)
		} else {
			g.send(s, msg.PacketId, &proto.SupplyBoxRewardRsp{Status: proto.StatusCode_StatusCode_BadReq, NextRewardTime: s.SupplyBoxNextRewardTime})
		}
		return
	}
	rsp := &proto.SupplyBoxRewardRsp{Status: proto.StatusCode_StatusCode_CfgNotFound, NextRewardTime: s.SupplyBoxNextRewardTime}
	defer func() { g.send(s, msg.PacketId, rsp) }()
	rules := config.GetGame().SupplyBox
	if rules != nil {
		if rules.Enabled != nil && !*rules.Enabled {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
	}
	stacks, valid := supplyBoxRewards(rules, rand.IntN)
	if !valid {
		return
	}
	values := gdconf.GetGlobalConfigConfigure("SupplyBox_Random_Time").GetValues()
	if len(values) != 2 {
		return
	}
	low, e1 := strconv.Atoi(values[0])
	high, e2 := strconv.Atoi(values[1])
	if e1 != nil || e2 != nil || low < 1 || high < low || high > 24*60 {
		return
	}
	interval := time.Duration(low+rand.IntN(high-low+1)) * time.Minute
	var changed []*proto.ItemDetail
	rsp, changed = s.ClaimSupplyBox(time.Now(), interval, stacks)
	if rsp.Status != proto.StatusCode_StatusCode_Ok {
		return
	}
	s.RememberLifeAction(msg.PacketId, req, rsp)
	s.SetActiveTime()
	s.SavePlayer()
	g.PackNoticeByItems(s, changed)
}

func supplyBoxRewards(rules *config.SupplyBoxRules, random func(int) int) ([]model.LifeBalance, bool) {
	rewards := []config.SupplyBoxReward{{ItemID: 101, Count: 1000}, {ItemID: 102, Count: 10}, {ItemID: 401, Count: 1}}
	groups := []config.SupplyBoxRandomReward{{ItemIDs: []uint32{3001, 3002, 3003, 3004, 3005, 3006}, MinCount: 2, MaxCount: 5}}
	if rules != nil {
		if rules.Rewards != nil {
			rewards = rules.Rewards
			groups = nil
		}
		if rules.RandomRewards != nil {
			groups = rules.RandomRewards
		}
	}
	if random == nil {
		return nil, false
	}
	for _, group := range groups {
		if len(group.ItemIDs) == 0 || len(group.ItemIDs) > 1000 || group.MinCount < 1 || group.MaxCount < group.MinCount || group.MaxCount > math.MaxInt32 {
			return nil, false
		}
		// Validate the whole pool; a malformed entry must not intermittently
		// fail claims depending on which item happened to be rolled.
		for _, id := range group.ItemIDs {
			if item := gdconf.GetItemConfigure(id); item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Material) {
				return nil, false
			}
		}
		index := random(len(group.ItemIDs))
		count := random(int(group.MaxCount - group.MinCount + 1))
		if index < 0 || index >= len(group.ItemIDs) || count < 0 || int64(count) > group.MaxCount-group.MinCount {
			return nil, false
		}
		rewards = append(rewards, config.SupplyBoxReward{ItemID: group.ItemIDs[index], Count: group.MinCount + int64(count)})
	}
	stacks := []model.LifeBalance{}
	for _, reward := range rewards {
		item := gdconf.GetItemConfigure(reward.ItemID)
		// Supply rewards use ordinary stacks; unique equipment needs its own
		// instance construction and cannot be granted as a malformed base item.
		if item == nil || reward.Count <= 0 {
			return nil, false
		}
		switch proto.EBagItemTag(item.NewBagItemTag) {
		case proto.EBagItemTag_EBagItemTag_Currency, proto.EBagItemTag_EBagItemTag_Material,
			proto.EBagItemTag_EBagItemTag_Food, proto.EBagItemTag_EBagItemTag_Item,
			proto.EBagItemTag_EBagItemTag_DyeStuff, proto.EBagItemTag_EBagItemTag_StrengthStone,
			proto.EBagItemTag_EBagItemTag_Baitbox:
		default:
			return nil, false
		}
		stacks = append(stacks, model.LifeBalance{ID: reward.ItemID, Count: reward.Count, Tag: proto.EBagItemTag(item.NewBagItemTag)})
	}
	return stacks, len(stacks) > 0
}
