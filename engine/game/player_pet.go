package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func petCapacity(s *model.Player) uint32 {
	return max(initialConfigID("PetBagOriginal"), s.PetCapacity)
}

func (g *Game) GetPetReq(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetPetReq)
	rsp := &proto.GetPetRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	pets := s.GetItemModel().GetItemPetInfoMap()
	keys := slices.Sorted(maps.Keys(pets))
	keys = slices.DeleteFunc(keys, func(k uint32) bool { v := pets[k]; return v == nil || v.ItemBaseInfo == nil })
	rsp.TotalNum = uint32(len(keys))
	end := req.EndIndex
	if end == 0 && req.StartIndex == 0 {
		end = rsp.TotalNum
	}
	if end < req.StartIndex {
		return
	}
	rsp.EndIndex = min(end, rsp.TotalNum)
	for _, id := range keys[min(req.StartIndex, rsp.EndIndex):rsp.EndIndex] {
		rsp.Pets = append(rsp.Pets, pets[id].GetPbPetInstance())
	}
	rsp.Status = 1
}

func (g *Game) ChangePet(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangePetReq)
	rsp := &proto.ChangePetRsp{Status: proto.StatusCode_StatusCode_BadReq, PetInstanceId: req.PetInstanceId}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	id := req.PetInstanceId
	if id != 0 && s.GetItemModel().GetItemPetInfoMap()[id] == nil {
		rsp.Status = proto.StatusCode_StatusCode_PetNotFound
		return
	}
	if s.GetSceneModel().CurPetInstanceId == id {
		rsp.Status = 1
		return
	}
	_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		p.GetSceneModel().CurPetInstanceId = id
		return nil, nil, 1
	})
	if rsp.Status == 1 {
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdataPet)
	}
}

func (g *Game) PetRename(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PetRenameReq)
	rsp := &proto.PetRenameRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	name := strings.TrimSpace(req.Name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 24 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return
	}
	if _, e := strconv.ParseFloat(name, 64); e == nil {
		return
	}
	_, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		pet := p.GetItemModel().GetItemPetInfoMap()[req.PetInstanceId]
		if pet == nil || pet.ItemBaseInfo == nil {
			return nil, nil, proto.StatusCode_StatusCode_PetNotFound
		}
		pet.Name = name
		return nil, []*proto.ItemDetail{pet.ItemDetail()}, 1
	})
	rsp.Status = status
	if status == 1 {
		rsp.Name = name
		rsp.PetInstanceId = req.PetInstanceId
		g.PackNoticeByItems(s, changed)
		if s.GetSceneModel().CurPetInstanceId == req.PetInstanceId {
			g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdataPet)
		}
	}
}

func (g *Game) PetCapture(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PetCaptureReq)
	rsp := &proto.PetCaptureRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	scene := g.worldHistoryScene(s)
	c := gdconf.GetPetCatalog()
	if c == nil || !gdconf.IsWorldScene(scene) || req.Hp == 0 || req.Hp > req.MaxHp {
		return
	}
	if req.CatchAreaId != 0 && !gdconf.GetMapEvents().Areas[scene][req.CatchAreaId] {
		return
	}
	monster := gdconf.GetMonsterCharacterConfigure(req.MonsterId)
	if monster == nil || !c.Species[uint32(monster.PetID)].DecisionCapture {
		return
	}
	item := gdconf.GetItemConfigure(req.CatcherId)
	cost := c.ToolCost[req.CatcherId]
	if cost <= 0 || item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Catcher) || item.Quality < 1 || item.Quality > 4 {
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		bag := p.GetItemModel()
		if uint32(len(bag.GetItemPetInfoMap())) >= petCapacity(p) {
			return nil, nil, proto.StatusCode_StatusCode_PetGridFull
		}
		_, delta, status := p.LifeTransaction(map[uint32]int64{req.CatcherId: cost}, nil, func() {})
		if status != 1 {
			return nil, nil, status
		}
		rates := [4]int{30, 50, 70, 100}
		if rand.IntN(100) >= rates[item.Quality-1] {
			return nil, delta, 1
		}
		pet := bag.AddItemPet(uint32(monster.PetID))
		if pet == nil {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		pet.CatchSceneId = scene
		pet.CatchAreaId = req.CatchAreaId
		reward := pet.ItemDetail()
		return []*proto.ItemDetail{reward}, append(delta, reward), 1
	})
	if rsp.Status == 1 {
		rsp.Success = len(rsp.Items) > 0
		g.PackNoticeByItems(s, changed)
	}
}

func (g *Game) PetDecompose(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PetDecomposeReq)
	rsp := &proto.PetDecomposeRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	c := gdconf.GetPetCatalog()
	if c == nil || len(req.PetInstanceIds) == 0 || len(req.PetInstanceIds) > int(initialConfigID("PetBagMax")) {
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		pets := p.GetItemModel().GetItemPetInfoMap()
		seen := map[uint32]bool{}
		totals := map[uint32]int64{}
		for _, id := range req.PetInstanceIds {
			if seen[id] || id == 0 || id == p.GetSceneModel().CurPetInstanceId {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			pet := pets[id]
			if pet == nil || pet.ItemBaseInfo == nil {
				return nil, nil, proto.StatusCode_StatusCode_PetNotFound
			}
			spec, ok := c.Species[pet.ItemId]
			if !ok {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			seen[id] = true
			for _, group := range spec.ReleaseReward {
				options := c.Release[group]
				if len(options) == 0 {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				r := options[rand.IntN(len(options))]
				totals[r.ReleaseRewardID] += r.ReleaseRewardCount
			}
		}
		rewards := []gdconf.ActivityReward{}
		for _, id := range slices.Sorted(maps.Keys(totals)) {
			rewards = append(rewards, gdconf.ActivityReward{ItemID: id, ItemNum: totals[id]})
		}
		return p.ActivityTransaction(nil, rewards, func(next *model.Player) proto.StatusCode {
			for id := range seen {
				delete(next.GetItemModel().GetItemPetInfoMap(), id)
			}
			return 1
		})
	})
	if rsp.Status == 1 {
		rsp.PetInstanceIds = slices.Clone(req.PetInstanceIds)
		g.PackNoticeByItems(s, changed)
	}
}

func (g *Game) expandPetBag(s *model.Player, item, n uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	_, changes, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		factor, limit := initialConfigID("PetBagExpandRadix"), initialConfigID("PetBagMax")
		if limit == 0 || factor == 0 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		size := uint64(petCapacity(p)) + uint64(n)*uint64(factor)
		if size > uint64(limit) {
			return nil, nil, proto.StatusCode_StatusCode_PetGridFull
		}
		return p.LifeTransaction(map[uint32]int64{item: int64(n)}, nil, func() { p.PetCapacity = uint32(size) })
	})
	if status == 1 {
		g.send(s, 0, &proto.PetWarehouseLimitNotice{Status: 1, WarehouseLimit: petCapacity(s)})
	}
	return changes, status
}
