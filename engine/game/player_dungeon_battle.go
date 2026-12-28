package game

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"time"
)

func localDungeonLoot(tag int32, world, playerLevel uint32) ([]model.LifeBalance, []model.EBagItemTag, error) {
	if tag < 2 {
		return nil, nil, nil
	}
	cap, err := gdconf.WorldEquipmentLevelCap(world, playerLevel)
	if err != nil {
		return nil, nil, err
	}
	specs := []gdconf.GameplayReward{{ItemID: 101, Min: 25, Max: 50}}
	// Client-verified combat templates only. Fixed/owned/imported items are not
	// replaced or removed by this random-pool selection.
	weapons := []uint32{}
	for _, item := range gdconf.GetItemByNewBagItemTag(2) {
		if item.Quality < 1 {
			continue
		}
		conf := gdconf.GetWeaponAllInfo(uint32(item.ID))
		if conf != nil && conf.WeaponInfo.NewWeaponSystemType != 6 && len(conf.PropertyGroup) > 0 {
			if allowed, _ := gdconf.WeaponRewardAllowed(uint32(item.ID)); allowed {
				weapons = append(weapons, uint32(item.ID))
			}
		}
	}
	if len(weapons) == 0 {
		return nil, nil, fmt.Errorf("local chest/combat reward has no verified weapon candidates")
	}
	specs = append(specs, gdconf.GameplayReward{ItemID: weapons[rand.IntN(len(weapons))], Min: 1, Max: 1})
	if tag == 3 {
		armor := []uint32{}
		for _, item := range gdconf.GetItemByNewBagItemTag(3) {
			// Keep the original quality range and reject placeholder templates.
			if item.Quality >= 0 && item.Quality <= 1 && gdconf.RandomArmorRewardAllowed(uint32(item.ID)) {
				armor = append(armor, uint32(item.ID))
			}
		}
		if len(armor) > 0 {
			specs = append(specs, gdconf.GameplayReward{ItemID: armor[rand.IntN(len(armor))], Min: 1, Max: 1})
		}
	}
	return model.PrepareGameplayItemsWithEquipmentCap(specs, rand.Int64N, cap)
}
func (g *Game) dungeonMonsterDead(s *model.Player, index, id uint32, tag int32, packet ...uint64) (*proto.DropItem, proto.StatusCode) {
	_, _, run := g.dungeonContext(s)
	if run == nil || run.Started == 0 || run.Ended > 0 || run.Receipt != nil {
		return nil, proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	var event string
	old := run.Kills[index]
	nonce, session, epoch := run.ZeroMonsterNonce, run.ZeroMonsterSession, run.ZeroMonsterEpoch
	if index == 0 {
		event = zeroMonsterEvent(packet, &nonce, s.LoginUUID, &session, &epoch)
		old = run.ZeroKills[event]
	}
	if old != nil {
		if old.Monster != id {
			return nil, proto.StatusCode_StatusCode_BadReq
		}
		if drop := run.Drops[old.Drop]; drop != nil {
			return monsterGroundDrop(drop), 1
		}
		return nil, 1
	}
	if len(run.Kills)+len(run.ZeroKills) >= 10000 {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	stacks, gear, err := g.monsterRewards(s, id, tag, true)
	if err != nil {
		reportRewardFailure("dungeon monster", err)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	coins, ground := splitMonsterCoins(stacks)
	var next uint32
	questChanged := map[uint32]bool{}
	_, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		info := checkpointDungeonObjectives(p)
		staged := p.DungeonRun
		kill := &model.DungeonKill{Monster: id, Tag: tag}
		if len(ground)+len(gear) > 0 {
			next = uint32(len(staged.Drops) + 1)
			if !p.AddDungeonDrop(model.NewDungeonDrop(next, ground, gear)) {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
			kill.Drop = next
		}
		if index == 0 {
			if staged.ZeroKills == nil {
				staged.ZeroKills = map[string]*model.DungeonKill{}
			}
			staged.ZeroKills[event] = kill
			staged.ZeroMonsterNonce, staged.ZeroMonsterEpoch = nonce, epoch
		} else {
			staged.Kills[index] = kill
		}
		advanceDungeonKillObjectives(p, info, id, tag)
		items, delta, code := p.GameplayTransaction(nil, coins, nil, func() {
			p.RecordActivityEvent(1, id, 1)
			p.RecordActivityEvent(86, 0, 1)
			p.RecordActivityEvent(106, staged.Parent, 1)
		})
		if code != 1 {
			return nil, nil, code
		}
		a, b, code := delegateGains(p, 1, map[uint32]uint32{id: 1}, questChanged)
		return append(items, a...), append(delta, b...), code
	})
	if status != proto.StatusCode_StatusCode_Ok {
		return nil, status
	}
	if index == 0 {
		s.DungeonRun.ZeroMonsterSession = session
	}
	g.notifyDungeonRewards(s, changed)
	g.questNotice(s, questChanged, nil)
	return monsterGroundDrop(s.DungeonRun.Drops[next]), 1
}
func (g *Game) dungeonPickup(s *model.Player, index uint32, pick int32) ([]*proto.ItemDetail, proto.StatusCode) {
	_, _, run := g.dungeonContext(s)
	if run == nil || run.Abandoned || run.Exited {
		return nil, proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	drop := run.Drops[index]
	if drop == nil {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	if drop.LocalActivity || drop.ChestPreview {
		return nil, proto.StatusCode_StatusCode_ModuleClose
	}
	// A negative index selects the whole drop; nonnegative indices select one slot.
	if pick < -1 || pick >= int32(len(drop.Items(proto.PackType_PackType_TempPack))) {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	if err := model.ValidateGameplayRewardGear(drop.Gear()); err != nil {
		reportRewardFailure("unclaimed dungeon drop", err)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if run.Receipt != nil {
		// Victory and reward collection do not remove the character from the
		// dungeon. Late pickups go straight into inventory, exactly once.
		granted, changed, status := s.GrantDungeonDrop(drop, pick)
		if changed != nil {
			g.notifyDungeonRewards(s, changed)
		}
		return granted, status
	}
	pending := 0
	for i := range drop.Items(proto.PackType_PackType_TempPack) {
		if (pick == -1 || int(pick) == i) && !drop.Picked && !drop.Selected[i] && !drop.Discarded[i] {
			pending++
		}
	}
	if len(run.TempPack().ItemInfos)+pending > 30 {
		return nil, proto.StatusCode_StatusCode_TempPackIsFull
	}
	return drop.Pick(pick), 1
}
func (g *Game) dungeonBattleState(s *model.Player, state proto.BattleState) {
	_, _, run := g.dungeonContext(s)
	if run == nil || run.Receipt != nil || run.Started == 0 {
		return
	}
	if state == proto.BattleState_BattleState_Fail {
		run.Failed = true
	}
	if state == proto.BattleState_BattleState_Finish {
		cfg := gdconf.GetDungeonConfigure(run.ID)
		if cfg != nil && cfg.NewMissionType == 7 {
			g.endDungeon(s, time.Now())
		}
	}
}
func dungeonBox(sd *model.SceneDungeon, index uint32) *model.TreasureBox {
	for _, box := range sd.Info.GetTreasureBoxes() {
		if box.Index == index || box.BoxId == index {
			return box
		}
	}
	return nil
}
func (g *Game) dungeonBoxOpen(s *model.Player, index uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	_, sd, run := g.dungeonContext(s)
	if run == nil || run.Started == 0 {
		return nil, proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	box := dungeonBox(sd, index)
	if box == nil {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if localSakuraBox(run, box) {
		return g.localSakuraChest(s, box, false)
	}
	if localHotpotBox(run, cfg, box) {
		return g.localHotpotChest(s, index, false)
	}
	if cfg != nil && cfg.NewMissionType == 7 {
		if !run.Won {
			return nil, proto.StatusCode_StatusCode_DungeonCantReward
		}
		return g.dungeonBoxPickup(s, index)
	}
	if cfg != nil && !specifiedPaidBox(cfg, box) {
		return g.ordinaryDungeonChest(s, box, true, -1, 0)
	}
	wasOpened, previousState := run.Boxes[box.BoxId], box.State
	run.Boxes[box.BoxId] = true
	box.State = proto.TreasureBoxState_TreasureBoxState_Open
	items, status := g.dungeonBoxPickup(s, index)
	if status != proto.StatusCode_StatusCode_Ok {
		box.State = previousState
		if !wasOpened {
			delete(run.Boxes, box.BoxId)
		}
	}
	return items, status
}
func (g *Game) dungeonBoxPickup(s *model.Player, index uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	return g.dungeonBoxPickupSelected(s, index, -1, 0)
}

func (g *Game) dungeonBoxPickupSelected(s *model.Player, index uint32, pick int32, packet uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	_, sd, run := g.dungeonContext(s)
	if run == nil {
		return nil, proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	box := dungeonBox(sd, index)
	if box == nil {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if localSakuraBox(run, box) {
		return g.localSakuraChest(s, box, true)
	}
	if localHotpotBox(run, cfg, box) {
		return g.localHotpotChest(s, index, true)
	}
	if cfg.NewConsumptionMode == 3 && gdconf.GetTreasureBoxConfigure(box.BoxId) == nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if cfg.NewMissionType == 7 {
		wasSettled := run.Receipt != nil
		rsp, changed := g.settleDungeonAtBox(s, box)
		if rsp.Status != 1 {
			return nil, rsp.Status
		}
		box.State = proto.TreasureBoxState_TreasureBoxState_Open
		run.Boxes[box.BoxId] = true
		if changed != nil {
			g.notifyDungeonRewards(s, changed)
		}
		if wasSettled {
			return nil, 1
		}
		return pb.Clone(rsp).(*proto.DungeonFinishRsp).Rewards, 1
	}
	if box.State != proto.TreasureBoxState_TreasureBoxState_Open {
		return nil, proto.StatusCode_StatusCode_DungeonCantReward
	}
	if specifiedPaidBox(cfg, box) {
		return g.specifiedDungeonBox(s, run, cfg, box)
	}
	return g.ordinaryDungeonChest(s, box, false, pick, packet)
}

func (g *Game) ordinaryDungeonChest(s *model.Player, box *model.TreasureBox, opening bool, pick int32, packet uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	if box == nil || gdconf.GetTreasureBoxConfigure(box.BoxId) == nil {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	items, changed, status := s.WorldRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		run := staged.DungeonRun
		if run == nil || run.Abandoned || run.Started == 0 {
			return nil, nil, proto.StatusCode_StatusCode_PlayerNotInDungeon
		}
		info := checkpointDungeonObjectives(staged)
		current := info.GetTreasureBoxes()[box.BoxId]
		if current == nil || current.Index != box.Index {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if !opening && current.State != proto.TreasureBoxState_TreasureBoxState_Open {
			return nil, nil, proto.StatusCode_StatusCode_DungeonCantReward
		}
		dropID := uint32(100000) + box.BoxId
		drop := run.Drops[dropID]
		if drop == nil && !opening {
			return nil, nil, proto.StatusCode_StatusCode_DungeonCantReward
		}
		if drop == nil {
			level, err := equipmentRewardPlayerLevel(staged)
			if err != nil {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			stacks, gear, err := localDungeonLoot(2, staged.GetSceneModel().GetWorldLevel(), level)
			if err != nil {
				reportRewardFailure("dungeon chest", err)
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			drop = model.NewDungeonDrop(dropID, stacks, gear)
			if !staged.AddDungeonDrop(drop) {
				return nil, nil, proto.StatusCode_StatusCode_SysErr
			}
		}
		drop.ChestPreview = true
		current.Loot = drop
		if opening {
			current.State = proto.TreasureBoxState_TreasureBoxState_Open
			run.Boxes[box.BoxId] = true
			info.ObjectiveBoxes[box.BoxId] = true
			refreshDungeonUniqueObjectives(staged, info)
			if !current.PreviewReady || current.PreviewSession != staged.LoginUUID {
				current.PickupReceipts = nil
			}
			current.PreviewReady, current.PreviewSession = true, staged.LoginUUID
			// Native OpenTreasureBox immediately sends Pickup(-1) for this
			// ordinary box. Opening supplies its preview, never its inventory grant.
			return boxPreview(current), nil, 1
		}
		if !current.PreviewReady || current.PreviewSession != staged.LoginUUID {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if packet != 0 {
			if prior := current.PickupReceipts[packet]; prior != nil {
				if prior.Pick != pick {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
				return cloneChestItems(prior.Items), nil, 1
			}
		}
		original := pick
		if pick != -1 {
			if pick < 0 || int(pick) >= len(current.PreviewSlots) {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			original = int32(current.PreviewSlots[pick])
		}
		items, delta, code := staged.GrantDungeonDrop(drop, original)
		if code != 1 {
			return nil, nil, code
		}
		if pick == -1 {
			current.PreviewSlots = nil
		} else {
			current.PreviewSlots = append(current.PreviewSlots[:pick], current.PreviewSlots[pick+1:]...)
		}
		if packet != 0 {
			if current.PickupReceipts == nil {
				current.PickupReceipts = map[uint32]*model.TreasurePickupReceipt{}
			}
			current.PickupReceipts[packet] = &model.TreasurePickupReceipt{Pick: pick, Items: cloneChestItems(items)}
		}
		return items, delta, 1
	})
	if status == 1 {
		g.notifyDungeonRewards(s, changed)
	}
	return items, status
}

func cloneChestItems(items []*proto.ItemDetail) []*proto.ItemDetail {
	out := make([]*proto.ItemDetail, len(items))
	for i, item := range items {
		out[i] = pb.Clone(item).(*proto.ItemDetail)
	}
	return out
}
