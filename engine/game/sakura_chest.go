package game

import (
	"math/rand/v2"
	"time"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// The two Sakura encounters recur with new dungeon IDs. Each has a single
// ticket chest. Respect explicit administrator bindings, including empty ones.
func localSakuraBox(run *model.DungeonRun, box *model.TreasureBox) bool {
	if run == nil || box == nil {
		return false
	}
	switch run.ID {
	case 9600103, 9600107:
		if box.BoxId != 39600103 {
			return false
		}
	case 9600104, 9600108:
		if box.BoxId != 39600104 {
			return false
		}
	default:
		return false
	}
	_, override := gdconf.GetGameplayRules().Dungeons[run.ID].BoxRewards[box.BoxId]
	return !override
}

// Local compatibility rule, not an assertion about the original server.
// Map the two encounters to the two complementary Sakura material groups.
// Never grant the unrelated general equipment groups or the separate
// all-objectives pools. Verify the actual resource rows before rolling.
func sakuraMaterials(run *model.DungeonRun, box *model.TreasureBox, level uint32) []gdconf.GameplayReward {
	if !localSakuraBox(run, box) {
		return nil
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	scene := gdconf.GetDungeonSceneInfo(run.ID)
	if cfg == nil || uint32(cfg.ID) != run.ID || cfg.NewMissionType != 5 || cfg.ItemID != 6020 || cfg.ItemNum != 1 ||
		cfg.NewTreasureBoxRewardType != 3 || !specifiedPaidBox(cfg, box) || scene == nil || scene.Info == nil {
		return nil
	}
	matches := 0
	for _, v := range scene.Info.GetCollectionTreasureInfos() {
		if v != nil && uint32(v.ID) == box.BoxId {
			if uint32(v.Index) != box.Index {
				return nil
			}
			matches++
		}
	}
	if matches != 1 {
		return nil
	}
	poolID, first, title := uint32(5040301), uint32(50403010), int32(9600103)
	if box.BoxId == 39600104 {
		poolID, first, title = 5040302, 50403013, 9600104
	}
	pool := gdconf.GetRewardPool(poolID)
	if cfg.TitleID != title || uint32(cfg.RewardID) == poolID || pool == nil || len(pool.RewardPoolGroup) < 3 {
		return nil
	}
	specs := make([]gdconf.GameplayReward, 0, 3)
	for i, item := range []uint32{6016, 6015, 6017} {
		group := pool.RewardPoolGroup[i]
		id := first + uint32(i)
		if group == nil || uint32(group.RewardPoolGroupID) != id {
			return nil
		}
		rows := gdconf.GetRewardItemPool(id)
		if rows == nil || len(rows.RewardItemPoolGroup) != 1 {
			return nil
		}
		r := rows.RewardItemPoolGroup[0]
		if r == nil || uint32(r.ItemID) != item || r.ItemMinCount < 1 || r.ItemMaxCount < r.ItemMinCount || r.ItemMaxCount > 13 ||
			len(r.NeedItems) != 0 || r.MinLevelLimit < 1 || r.MaxLevelLimit < r.MinLevelLimit ||
			level < uint32(r.MinLevelLimit) || level > uint32(r.MaxLevelLimit) {
			return nil
		}
		specs = append(specs, gdconf.GameplayReward{ItemID: item, Min: int64(r.ItemMinCount), Max: int64(r.ItemMaxCount)})
	}
	return specs
}

func validSakuraPreview(d *model.DungeonDrop, key, activity uint32, specs []gdconf.GameplayReward) bool {
	if d == nil || d.Index != key || !d.LocalActivity || d.SakuraActivity != activity ||
		d.Picked || len(d.Stacks) != len(specs) || len(d.Gear()) != 0 || len(d.Selected)+len(d.Granted)+len(d.Discarded) != 0 {
		return false
	}
	for i, v := range specs {
		got := d.Stacks[i]
		cfg := gdconf.GetItemConfigure(v.ItemID)
		if cfg == nil || got.ID != v.ItemID || got.Tag != proto.EBagItemTag(cfg.NewBagItemTag) || got.Unique ||
			got.Count < v.Min || got.Count > v.Max {
			return false
		}
	}
	return true
}

// Open publishes one durable preview. Pickup grants the same three stacks
// and debits one ticket in the same snapshot, including after settlement.
func (g *Game) localSakuraChest(s *model.Player, box *model.TreasureBox, pickup bool) ([]*proto.ItemDetail, proto.StatusCode) {
	run := s.DungeonRun
	if run == nil || run.Started <= 0 || run.Failed || run.Abandoned || run.Exited || !run.Won || run.Ended <= 0 {
		return nil, proto.StatusCode_StatusCode_DungeonCantReward
	}
	policy := gdconf.GetActivityPolicy()
	if policy == nil || !gdconf.SakuraEventEnabled(time.Now()) || (policy.SceneActivity != 4001 && policy.SceneActivity != 5082) {
		return nil, proto.StatusCode_StatusCode_ModuleClose
	}
	basic, ok := db.GetGameBasic(s.UserId)
	if !ok {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	specs := sakuraMaterials(run, box, s.CurrentLevel(basic.Level))
	if len(specs) != 3 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	costs, err := dungeonFee(gdconf.GetDungeonConfigure(run.ID))
	if err != nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	items, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		r := p.DungeonRun
		id := box.BoxId
		staged := p.GetDungeonModel().GetDungeonInScene(r.Parent, r.ID).TreasureBoxes[id]
		if staged == nil || staged.Index != box.Index {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if r.ActivityChestClaims[id] {
			return nil, nil, 1
		}
		if staged.FeePaid || r.Boxes[id] {
			return nil, nil, proto.StatusCode_StatusCode_DungeonCantReward
		}
		key := uint32(100000) + id
		drop := r.Drops[key]
		if drop == nil {
			if pickup {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			stacks, gear, e := model.PrepareGameplayItems(specs, rand.Int64N)
			if e != nil || len(gear) != 0 {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			drop = model.NewDungeonDrop(key, stacks, nil)
			drop.LocalActivity = true
			drop.SakuraActivity = policy.SceneActivity
			if !p.AddDungeonDrop(drop) {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
		}
		if !validSakuraPreview(drop, key, policy.SceneActivity, specs) {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if !pickup {
			staged.State = proto.TreasureBoxState_TreasureBoxState_Open
			return drop.Items(proto.PackType_PackType_TempStorageArea), nil, 1
		}
		if staged.State != proto.TreasureBoxState_TreasureBoxState_Open {
			return nil, nil, proto.StatusCode_StatusCode_DungeonCantReward
		}
		return p.GameplayTransaction(costs, drop.Stacks, nil, func() {
			staged.FeePaid = true
			if r.ActivityChestClaims == nil {
				r.ActivityChestClaims = map[uint32]bool{}
			}
			r.ActivityChestClaims[id] = true
			if r.Boxes == nil {
				r.Boxes = map[uint32]bool{}
			}
			r.Boxes[id] = true
			drop.Granted = map[int]bool{}
			for i := range drop.Stacks {
				drop.Granted[i] = true
			}
		})
	})
	if status == 1 && len(changed) > 0 {
		g.notifyDungeonRewards(s, changed)
	}
	return items, status
}
