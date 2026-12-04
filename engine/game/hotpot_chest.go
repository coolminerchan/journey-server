package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
)

func localHotpotBox(run *model.DungeonRun, cfg *excel.DungeonConfigure, box *model.TreasureBox) bool {
	p := gdconf.GetActivityChestRewardPolicy()
	if p == nil || !p.Enabled || run == nil || cfg == nil || box == nil || run.ID != p.DungeonID || uint32(cfg.ID) != p.DungeonID || box.BoxId != p.BoxID {
		return false
	}
	// An administrator's existing explicit world binding (even an empty one)
	// retains its previous semantics and takes priority over this shared rule.
	_, explicit := gdconf.GetGameplayRules().Dungeons[run.ID].BoxRewards[box.BoxId]
	return !explicit
}

func (g *Game) localHotpotChest(s *model.Player, index uint32, pickup bool) ([]*proto.ItemDetail, proto.StatusCode) {
	_, sd, run := g.dungeonContext(s)
	if run == nil || run.Started <= 0 || run.Abandoned || run.Exited || run.Failed {
		return nil, proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	box := dungeonBox(sd, index)
	cfg := gdconf.GetDungeonConfigure(run.ID)
	policy := gdconf.GetActivityChestRewardPolicy()
	if !localHotpotBox(run, cfg, box) || !gdconf.HotpotActivityEnabled() {
		return nil, proto.StatusCode_StatusCode_ModuleClose
	}
	items, changed, status := s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		r := shadow.DungeonRun
		info := shadow.GetDungeonModel().GetDungeonInScene(r.Parent, r.ID)
		stagedBox := info.TreasureBoxes[box.BoxId]
		if stagedBox == nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if r.ActivityChestClaims[box.BoxId] {
			return nil, nil, 1
		}
		key := uint32(100000) + box.BoxId
		drop := r.Drops[key]
		if !pickup {
			if drop == nil {
				stacks, gear, e := model.PrepareGameplayItems(policy.Rewards, rand.Int64N)
				if e != nil || len(gear) != 0 {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				drop = model.NewDungeonDrop(key, stacks, nil)
				drop.LocalActivity = true
				if !shadow.AddDungeonDrop(drop) {
					return nil, nil, proto.StatusCode_StatusCode_SysErr
				}
			}
			if !drop.LocalActivity {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			stagedBox.State = proto.TreasureBoxState_TreasureBoxState_Open
			return drop.Items(proto.PackType_PackType_TempStorageArea), nil, 1
		}
		if drop == nil || !drop.LocalActivity {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		// Recheck actual item configuration before consuming the ticket. A stale
		// or tampered pending preview cannot substitute different local rewards.
		stacks, gear, e := model.PrepareGameplayItems(policy.Rewards, rand.Int64N)
		if e != nil || len(gear) != 0 || len(drop.Stacks) != len(stacks) {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		for i, want := range stacks {
			if drop.Stacks[i] != want {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
		}
		costs, e := dungeonFee(cfg)
		if e != nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		return shadow.GameplayTransaction(costs, stacks, nil, func() {
			stagedBox.FeePaid = true
			stagedBox.State = proto.TreasureBoxState_TreasureBoxState_Open
			if r.ActivityChestClaims == nil {
				r.ActivityChestClaims = map[uint32]bool{}
			}
			r.ActivityChestClaims[box.BoxId] = true
			if r.Boxes == nil {
				r.Boxes = map[uint32]bool{}
			}
			r.Boxes[box.BoxId] = true
			if drop.Granted == nil {
				drop.Granted = map[int]bool{}
			}
			for i := range drop.Stacks {
				drop.Granted[i] = true
			}
		})
	})
	if status == 1 {
		box.State = proto.TreasureBoxState_TreasureBoxState_Open
		if pickup && s.DungeonRun.ActivityChestClaims[box.BoxId] {
			box.FeePaid = true
		}
		if len(changed) > 0 {
			g.notifyDungeonRewards(s, changed)
		}
	}
	return items, status
}
