package game

import (
	"fmt"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"time"
)

func sandbagDrop(pool, level uint32) (gdconf.ActivityReward, error) {
	var choices []gdconf.ActivityReward
	var maximum []int64
	for _, p := range gdconf.GetRewardItemPoolByRewardId(pool) {
		if p.ItemID <= 0 || p.ItemMinCount < 1 || p.ItemMaxCount < p.ItemMinCount || int32(level) < p.MinLevelLimit || p.MaxLevelLimit > 0 && int32(level) > p.MaxLevelLimit {
			continue
		}
		choices = append(choices, gdconf.ActivityReward{ItemID: uint32(p.ItemID), ItemNum: int64(p.ItemMinCount)})
		maximum = append(maximum, int64(p.ItemMaxCount))
	}
	if len(choices) == 0 {
		return gdconf.ActivityReward{}, fmt.Errorf("no sandbag reward for level %d", level)
	}
	i := rand.IntN(len(choices))
	r := choices[i]
	r.ItemNum += rand.Int64N(maximum[i] - r.ItemNum + 1)
	return r, nil
}
func (g *Game) sandbagNotice(p *model.Player, id uint32, scope string) {
	if v, e := db.ReadSandbag(p.UserId, id, scope, time.Now()); e == nil {
		g.send(p, 0, &proto.ActivitySandbagNotice{Status: 1, Info: []*proto.PlayerActivitySandbag{v}})
	}
}
func (g *Game) ActivitySandbagHit(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivitySandbagHitReq)
	rsp := &proto.ActivitySandbagHitRsp{Status: 3}
	g.runRewardRequest(p, msg, rsp, func() {
		c, row, ok := activeActivity(req.ActivityId, 12)
		if !ok {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		cfg := c.Sandbags[row.Template()]
		if req.NpcId != cfg.ObjectID || g.worldHistoryScene(p) != 9999 || req.HitCount < 1 || req.HitCount > 100 {
			return
		}
		scope := gdconf.GetActivityPolicy().EventScope(row.ID)
		boxes, e := db.RecordSandbagHit(p.UserId, scope, req.HitCount, cfg.ActivityInteractionItem, time.Now(), func(pool uint32) (gdconf.ActivityReward, error) { return sandbagDrop(pool, p.CurrentLevel(1)) })
		if e != nil {
			rsp.Status = proto.StatusCode_StatusCode_SysErr
			return
		}
		if g.sandbagDirty == nil {
			g.sandbagDirty = map[uint32]string{}
		}
		g.sandbagDirty[row.ID] = scope
		rsp.Status, rsp.ActivityId, rsp.NpcId, rsp.HitCount = 1, req.ActivityId, req.NpcId, req.HitCount
		if len(boxes) > 0 {
			g.send(p, 0, &proto.ActivitySandbagDropNotice{Status: 1, ActivityId: req.ActivityId, BoxList: boxes})
		}
		g.sandbagNotice(p, row.ID, scope)
	})
}
func (g *Game) ActivitySandbagReward(p *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivitySandbagRewardReq)
	rsp := &proto.ActivitySandbagRewardRsp{Status: 3}
	g.runRewardRequest(p, msg, rsp, func() {
		c, row, ok := activeActivity(req.ActivityId, 12)
		if !ok {
			rsp.Status = proto.StatusCode_StatusCode_ModuleClose
			return
		}
		if req.RewardType != 0 && req.RewardType != 1 {
			return
		}
		scope := gdconf.GetActivityPolicy().EventScope(row.ID)
		tiers := req.RewardType == 1
		rewards, e := db.PlanSandbagRewards(p.UserId, scope, req.SeqList, tiers, c.Sandbags[row.Template()])
		if e != nil {
			return
		}
		var changed []*proto.ItemDetail
		rsp.Rewards, changed, rsp.Status = p.OperatorRewards(rewards, func(before, after []byte) error {
			return db.CommitSandbagClaim(p.UserId, scope, req.SeqList, tiers, before, after)
		})
		if rsp.Status != 1 {
			return
		}
		rsp.ActivityId, rsp.SeqList = row.ID, req.SeqList
		g.notifyCommittedRewards(p, changed)
		g.sandbagNotice(p, row.ID, scope)
	})
}
