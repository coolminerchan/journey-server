package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
	"time"
)

func dynamicWorldBox(box *model.TreasureBox) bool {
	return box != nil && box.Index >= 0x60000000 && box.Index < 0x70000000
}

func boxPreview(box *model.TreasureBox) []*proto.ItemDetail {
	items := box.Loot.Items(proto.PackType_PackType_TempStorageArea)
	box.PreviewSlots = nil
	var out []*proto.ItemDetail
	for i, item := range items {
		if !box.Loot.Selected[i] && !box.Loot.Discarded[i] {
			// The UI's 1-based dictionary is converted to zero-based wire
			// selectors before ReqTreasureBoxPickup. Keep temporary-pack IDs
			// independent and map this preview to durable original drop slots.
			box.PreviewSlots = append(box.PreviewSlots, i)
			out = append(out, item)
		}
	}
	return out
}

func (g *Game) openDynamicWorldBox(s *model.Player, index uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	return g.openWorldBoxPreview(s, index, true)
}

func (g *Game) openStaticWorldBox(s *model.Player, index uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	items, _, status := s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		items, status := g.openWorldBoxPreview(shadow, index, false)
		return items, nil, status
	})
	return items, status
}

func (g *Game) openWorldBoxPreview(s *model.Player, index uint32, dynamic bool) ([]*proto.ItemDetail, proto.StatusCode) {
	sp := g.getWordInfo().getScenePlayer(s)
	box := worldChest(s, sp, index)
	if box == nil || dynamicWorldBox(box) != dynamic || box.Index != index {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	if dynamic && box.RefreshExpired(time.Now()) {
		return nil, proto.StatusCode_StatusCode_BadReq
	}
	if status := g.worldChestOpen(s, index); status != 1 {
		return nil, status
	}
	if box.LootClaimed || box.Loot == nil {
		return nil, 1
	}
	if err := model.ValidateGameplayRewardGear(box.Loot.Gear()); err != nil {
		reportRewardFailure("world chest preview", err)
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	bag := sp.CurScene.GetTempPack()
	if !box.Loot.PersistentWorld && bag.WorldDrops[box.Loot.Index] != box.Loot {
		old := box.Loot
		staged := bag.StageWorldDrop(old.Stacks, old.Gear())
		if staged == nil {
			return nil, proto.StatusCode_StatusCode_SysErr
		}
		staged.Selected, staged.Granted, staged.Discarded = old.Selected, old.Granted, old.Discarded
		box.Loot = staged
		box.PickupReceipts = nil
	}
	if !box.PreviewReady || box.PreviewSession != s.LoginUUID {
		box.PickupReceipts = nil
	}
	box.PreviewSession = s.LoginUUID
	box.PreviewReady = true
	items := boxPreview(box)
	s.SetActiveTime()
	if dynamic {
		s.SavePlayer()
	}
	return items, 1
}

func (g *Game) pickupDynamicWorldBox(s *model.Player, index uint32, pick int32, packet uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return g.pickupWorldBoxPreview(s, index, pick, packet, true)
}

func (g *Game) pickupStaticWorldBox(s *model.Player, index uint32, pick int32, packet uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return g.pickupWorldBoxPreview(shadow, index, pick, packet, false)
	})
}

func (g *Game) pickupWorldBoxPreview(s *model.Player, index uint32, pick int32, packet uint32, dynamic bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	box := worldChest(s, g.getWordInfo().getScenePlayer(s), index)
	if box == nil || dynamicWorldBox(box) != dynamic || box.Index != index {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	legacyClaimed := !dynamic && box.State == proto.TreasureBoxState_TreasureBoxState_Open && (!box.LocalOpened || box.LootClaimed || box.Loot == nil)
	if box.RefreshExpired(time.Now()) && (dynamic || !legacyClaimed) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	samePreview := box.PreviewReady && box.PreviewSession == s.LoginUUID
	if samePreview && packet != 0 {
		if prior := box.PickupReceipts[packet]; prior != nil {
			if prior.Pick != pick {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			out := make([]*proto.ItemDetail, len(prior.Items))
			for i, item := range prior.Items {
				out[i] = pb.Clone(item).(*proto.ItemDetail)
			}
			return out, nil, 1
		}
	}
	// v2 awarded static-box items during Open. Its client's subsequent Pickup
	// must be allowed to close the panel without granting those items again.
	// The same no-award acknowledgement also preserves imported real claims.
	if legacyClaimed {
		return nil, nil, proto.StatusCode_StatusCode_Ok
	}
	if !box.LocalOpened || box.Loot == nil || !samePreview {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if box.LootClaimed {
		return nil, nil, 1
	}
	original := pick
	if pick != -1 {
		if pick < 0 || int(pick) >= len(box.PreviewSlots) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		original = int32(box.PreviewSlots[pick])
	}
	return g.worldChestPickupSelected(s, index, original, func(items []*proto.ItemDetail) {
		// Native RefreshTreasureCallback compacts the remaining UI keys after
		// a successful single pick. A replay returns above without compacting.
		if pick == -1 {
			box.PreviewSlots = nil
		} else {
			box.PreviewSlots = append(box.PreviewSlots[:pick], box.PreviewSlots[pick+1:]...)
		}
		if packet != 0 {
			if box.PickupReceipts == nil {
				box.PickupReceipts = map[uint32]*model.TreasurePickupReceipt{}
			}
			stored := make([]*proto.ItemDetail, len(items))
			for i, item := range items {
				stored[i] = pb.Clone(item).(*proto.ItemDetail)
			}
			box.PickupReceipts[packet] = &model.TreasurePickupReceipt{Pick: pick, Items: stored}
		}
	})
}
