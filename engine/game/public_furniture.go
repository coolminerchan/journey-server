package game

import (
	"sync"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

// Public furniture belongs to one scene membership. Inventory and home layouts
// remain authoritative and are never changed by these temporary placements.
type plazaFurnitureSlot struct {
	member   *ScenePlayer
	heldID   int64
	heldItem uint32
	placed   *proto.FurnitureDetailsInfo
}

type plazaFurnitureState struct {
	mu    sync.RWMutex // Scene snapshots can also be requested outside the channel loop.
	slots map[uint32]*plazaFurnitureSlot
}

type plazaFurnitureRequest struct {
	member *ScenePlayer
	msg    *alg.GameMsg
	done   chan struct{}
}

// Read inventory on the game loop. The channel loop owns instance issuance,
// placement and broadcasts; admission and departure use the same loop.
func (g *Game) publicFurniture(player *model.Player, msg *alg.GameMsg) {
	member := g.getWordInfo().getScenePlayer(player)
	if member == nil || member.Player != player || member.channelInfo == nil {
		g.sendRequestStatus(player, msg, proto.StatusCode_StatusCode_PlayerNotInChannel)
		return
	}
	world, ok := member.CurScene.(*model.ScenePlayerInfo)
	if !ok || world == nil || member.channelInfo.SceneInfo == nil || member.ChannelId != member.channelInfo.ChannelId || world.SceneId != member.channelInfo.SceneInfo.SceneId {
		g.sendRequestStatus(player, msg, proto.StatusCode_StatusCode_PlayerNotInChannel)
		return
	}
	switch q := msg.Body.(type) {
	case *proto.HandingFurnitureReq:
		if !availablePublicFurniture(player, q.ItemId) {
			g.sendRequestStatus(player, msg, proto.StatusCode_StatusCode_FurnitureNumLimit)
			return
		}
	case *proto.PlaceFurnitureReq:
		if !availablePublicFurniture(player, q.FurnitureItemId) {
			g.sendRequestStatus(player, msg, proto.StatusCode_StatusCode_FurnitureNumLimit)
			return
		}
	}
	c := member.channelInfo
	request := &plazaFurnitureRequest{member: member, msg: msg, done: make(chan struct{})}
	if c.plazaRequests == nil {
		c.applyPublicFurniture(request)
		return
	}
	select {
	case c.plazaRequests <- request:
		// Once the channel loop receives the unbuffered request, it finishes
		// processing it before checking shutdown again.
		<-request.done
	case <-c.doneChan:
		g.sendRequestStatus(player, msg, proto.StatusCode_StatusCode_PlayerNotInChannel)
	}
}

func availablePublicFurniture(player *model.Player, itemID uint32) bool {
	if player.Item == nil || itemID == 0 {
		return false
	}
	template := gdconf.GetHomeItemConfigure(itemID)
	if template == nil || template.GetItemID() != int32(itemID) || template.GetPath() == "" {
		return false
	}
	item := player.Item.ItemBaseInfo[itemID]
	if item == nil || item.ItemId != itemID || item.ItemType != proto.EBagItemTag_EBagItemTag_Furniture || item.PackType != proto.PackType_PackType_Inventory || item.Num < 1 {
		return false
	}
	home := player.Item.FurnitureItemMap[itemID]
	return home == nil || (home.ItemId == itemID && home.Num >= 0 && home.Num < item.Num)
}

func (c *ChannelInfo) applyPublicFurniture(r *plazaFurnitureRequest) {
	defer close(r.done)
	member := r.member
	if c.channelType != model.ChannelTypePublic || c.allPlayer[member.UserId] != member {
		c.game.sendRequestStatus(member.Player, r.msg, proto.StatusCode_StatusCode_PlayerNotInChannel)
		return
	}
	response, removed, placed := c.publicFurnitureState.apply(member, r.msg.Body)
	if response == nil {
		c.game.sendRequestStatus(member.Player, r.msg, proto.StatusCode_StatusCode_BadReq)
		return
	}
	c.sendPlayer(member, r.msg.PacketId, response)
	if removed != nil {
		c.notifyPublicFurnitureRemoved(removed)
	}
	if placed != nil {
		c.sendAllPlayer(0, &proto.SceneGardenFurnitureUpdateNotice{Status: 1, FurnitureInfo: placed})
	}
}

// Returns the reply, the previous placement to remove, and the new placement.
func (state *plazaFurnitureState) apply(member *ScenePlayer, body any) (pb.Message, *proto.FurnitureDetailsInfo, *proto.FurnitureDetailsInfo) {
	state.mu.Lock()
	defer state.mu.Unlock()
	slot := state.slots[member.UserId]
	if slot != nil && slot.member != member {
		return nil, nil, nil
	}
	switch q := body.(type) {
	case *proto.HandingFurnitureReq:
		if slot == nil {
			if state.slots == nil {
				state.slots = make(map[uint32]*plazaFurnitureSlot)
			}
			slot = &plazaFurnitureSlot{member: member}
			state.slots[member.UserId] = slot
		}
		if slot.heldID > 0 && slot.heldItem == q.ItemId {
			return &proto.HandingFurnitureRsp{Status: 1, FurnitureId: slot.heldID}, nil, nil
		}
		previous := slot.current()
		slot.placed = nil
		slot.heldID, slot.heldItem = model.NextFurnitureId(), q.ItemId
		return &proto.HandingFurnitureRsp{Status: 1, FurnitureId: slot.heldID}, previous, nil
	case *proto.PlaceFurnitureReq:
		if slot == nil || q.FurnitureId <= 0 {
			return nil, nil, nil
		}
		old := slot.placed
		same := old != nil && old.FurnitureId == q.FurnitureId && old.FurnitureItemId == q.FurnitureItemId
		if !same && (slot.heldID != q.FurnitureId || slot.heldItem != q.FurnitureItemId) {
			return nil, nil, nil
		}
		info := &proto.FurnitureDetailsInfo{FurnitureId: q.FurnitureId, FurnitureItemId: q.FurnitureItemId, Pos: q.Pos, Rotation: q.Rot, LayerNum: q.LayerNum}
		rsp := &proto.PlaceFurnitureRsp{Status: 1, FurnitureDetailsInfo: info}
		if same && pb.Equal(old, info) {
			return rsp, nil, nil
		}
		slot.placed = info
		if slot.heldID == q.FurnitureId {
			slot.heldID, slot.heldItem = 0, 0
		}
		if same {
			old = nil
		}
		return rsp, old, info
	case *proto.TakeOutFurnitureReq:
		if slot == nil || slot.placed == nil || q.FurnitureId != slot.placed.FurnitureId {
			return nil, nil, nil
		}
		old := slot.placed
		slot.placed = nil
		if !q.IsPutInPackage {
			slot.heldID, slot.heldItem = old.FurnitureId, old.FurnitureItemId
			// The client now carries this same instance via action 7001.
			old = nil
		}
		return &proto.TakeOutFurnitureRsp{Status: 1, FurnitureId: q.FurnitureId}, old, nil
	case *proto.TakeOutHandingFurnitureReq:
		if slot == nil || q.FurnitureId <= 0 {
			return nil, nil, nil
		}
		var old *proto.FurnitureDetailsInfo
		switch {
		case slot.heldID == q.FurnitureId:
			old = slot.current()
			slot.heldID, slot.heldItem = 0, 0
		case slot.placed != nil && slot.placed.FurnitureId == q.FurnitureId:
			old = slot.placed
			slot.placed = nil
		default:
			return nil, nil, nil
		}
		return &proto.TakeOutHandingFurnitureRsp{Status: 1, FurnitureId: q.FurnitureId}, old, nil
	}
	return nil, nil, nil
}

func (slot *plazaFurnitureSlot) current() *proto.FurnitureDetailsInfo {
	if slot.heldID != 0 {
		return &proto.FurnitureDetailsInfo{FurnitureId: slot.heldID, FurnitureItemId: slot.heldItem}
	}
	return slot.placed
}

// A new arrival learns settled objects from SceneGardenData. Other players'
// held objects use the same per-player action as a successful pickup.
func (c *ChannelInfo) syncPublicHands(member *ScenePlayer) {
	c.publicFurnitureState.mu.RLock()
	var hands []*proto.SceneInterActionPlayStatusNotice
	for uid, slot := range c.publicFurnitureState.slots {
		if uid != member.UserId && slot.heldID != 0 {
			hands = append(hands, &proto.SceneInterActionPlayStatusNotice{Status: 1, PlayerId: uid, PushType: proto.InterActionPushType_InterActionPushType_AddKeepingStatus, ActionStatus: &proto.ScenePlayerActionStatus{Id: 7001, Value1: slot.heldID, Value2: int64(slot.heldItem)}})
		}
	}
	c.publicFurnitureState.mu.RUnlock()
	for _, notice := range hands {
		c.sendPlayer(member, 0, notice)
	}
}

func (state *plazaFurnitureState) appendSnapshot(objects map[int64]*proto.SceneGardenOtherPlayerData) {
	state.mu.RLock()
	defer state.mu.RUnlock()
	for owner, slot := range state.slots {
		if info := slot.placed; info != nil {
			objects[info.FurnitureId] = &proto.SceneGardenOtherPlayerData{PlayerId: owner, FurnitureInfo: info}
		}
	}
}

func (state *plazaFurnitureState) hasPlacements() bool {
	state.mu.RLock()
	defer state.mu.RUnlock()
	for _, slot := range state.slots {
		if slot.placed != nil {
			return true
		}
	}
	return false
}

func (state *plazaFurnitureState) isHolding(member *ScenePlayer) bool {
	state.mu.RLock()
	defer state.mu.RUnlock()
	slot := state.slots[member.UserId]
	return slot != nil && slot.member == member && slot.heldID != 0
}

func (c *ChannelInfo) removePublicFurniture(member *ScenePlayer) {
	state := &c.publicFurnitureState
	state.mu.Lock()
	slot := state.slots[member.UserId]
	if slot == nil || slot.member != member {
		state.mu.Unlock()
		return
	}
	delete(state.slots, member.UserId)
	state.mu.Unlock()
	if object := slot.current(); object != nil {
		c.notifyPublicFurnitureRemoved(object)
	}
}

func (c *ChannelInfo) notifyPublicFurnitureRemoved(info *proto.FurnitureDetailsInfo) {
	c.sendAllPlayer(0, &proto.SceneGardenFurnitureRemoveNotice{Status: 1, FurnitureId: info.FurnitureId, ItemId: info.FurnitureItemId})
}
