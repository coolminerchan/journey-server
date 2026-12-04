package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Explicit local fallback: one committed failed cooking RPC produces one
// configured dark dish. A batch consists of one RPC per result. Failure stays
// failure; successful recipe counters and ordinary output are not advanced.
func cookingFailureDish(p *model.Player, packet uint32, rsp *proto.HandicraftRsp, notice *proto.PackNotice, changed map[uint32]bool) proto.StatusCode {
	const id uint32 = 5013000
	item, utility := gdconf.GetItemConfigure(id), gdconf.GetLifeUtilityConfig()
	if item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Food) || item.RelateID != int32(id) || utility == nil {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	food := utility.Foods[id]
	if food == nil || food.BuffID == 0 || food.NewCookFoodEffectType != 1 || food.FoodEffectTypeParam < 1 || food.FoodEffectTypeParam > 86400 {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	items, delta, code := p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: id, ItemNum: 1}}, nil)
	if code != 1 {
		return code
	}
	rsp.LifeCommonResult.ResultItems = append(rsp.LifeCommonResult.ResultItems, items...)
	notice.Items = append(notice.Items, delta...)
	_, updates, code := delegateGains(p, 20, map[uint32]uint32{id: 1}, changed)
	if code != 1 {
		return code
	}
	notice.Items = append(notice.Items, updates...)
	// The lower-level craft receipt was made before the fallback result was
	// attached. Publish the full same response with the same enclosing commit.
	receipt, ok := p.CraftSession.Receipts[packet]
	if !ok {
		return proto.StatusCode_StatusCode_SysErr
	}
	receipt.Response = pb.Clone(rsp).(*proto.HandicraftRsp)
	p.CraftSession.Receipts[packet] = receipt
	return 1
}
