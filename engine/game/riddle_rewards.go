package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
)

func (g *Game) stageRiddleBox(s *model.Player, scene, id uint32, repeated bool) (*proto.DynamicTreasureBoxBaseData, proto.StatusCode) {
	c := gdconf.GetPreservedWorld()
	r, ok := c.Riddles[id]
	if !ok || id >= 0x01000000 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	pool, kind := r.RewardPoolID, r.NewGainRewardType
	if repeated {
		pool, kind = r.RepeatRewardPoolID, r.NewRepeatGainRewardType
	}
	// The client configuration's Riddle rewards reference the direct item pool;
	// they are not RewardPool wrapper IDs and are not the global type selector.
	if kind != 1 || pool == 0 || gdconf.GetRiddleTreasureBoxConfigure(pool) == nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	row := gdconf.GetRewardItemPool(pool)
	if row == nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	boxes := s.GetSceneModel().GetSceneInfo(scene).GetTreasurBoxs()
	index := uint32(0x61000000) + id
	if box := boxes[index]; box != nil && box.LocalOpened && !box.LootClaimed && box.Loot != nil {
		return &proto.DynamicTreasureBoxBaseData{BoxId: box.BoxId, Index: index, MaxQuality: 1}, 1
	}
	level := progressLevel(s)
	specs := []gdconf.GameplayReward{}
	for _, reward := range row.RewardItemPoolGroup {
		if len(reward.NeedItems) > 0 || reward.ItemID <= 0 || reward.ItemMinCount <= 0 || reward.ItemMaxCount < reward.ItemMinCount {
			return nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if level < uint32(reward.MinLevelLimit) || level > uint32(reward.MaxLevelLimit) {
			continue
		}
		specs = append(specs, gdconf.GameplayReward{ItemID: uint32(reward.ItemID), Min: int64(reward.ItemMinCount), Max: int64(reward.ItemMaxCount)})
	}
	if len(specs) == 0 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	stacks, gear, e := model.PrepareGameplayItems(specs, rand.Int64N)
	if e != nil {
		reportRewardFailure("riddle fixed reward", e)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	box := &model.TreasureBox{BoxId: pool, Index: index, Type: proto.ETreasureBoxType_ETreasureBoxType_Riddle, State: proto.TreasureBoxState_TreasureBoxState_Open, LocalOpened: true, Loot: model.NewDungeonDrop(0, stacks, gear)}
	boxes[index] = box
	return &proto.DynamicTreasureBoxBaseData{BoxId: pool, Index: index, MaxQuality: 1}, 1
}
