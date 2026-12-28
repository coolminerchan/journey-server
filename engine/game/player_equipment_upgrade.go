package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"maps"
	"slices"
)

func (g *Game) enhanceEquipment(s *model.Player, weapon bool, id uint32) (uint32, proto.StatusCode) {
	var level, wearer uint32
	_, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		bag := p.GetItemModel()
		var template, property uint32
		var detail model.EBagItemTag
		var strength, exp *uint32
		if weapon {
			e := bag.GetItemWeaponInfo(id)
			if e == nil || e.ItemBaseInfo == nil {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			detail, template, property, strength, exp, wearer = e, e.WeaponId, e.PropertyIndex, &e.StrengthLevel, &e.StrengthExp, e.WearerId
		} else {
			e := bag.GetItemArmorInfo(id)
			if e == nil || e.ItemBaseInfo == nil {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			detail, template, property, strength, exp, wearer = e, e.ArmorId, e.PropertyIndex, &e.StrengthLevel, &e.StrengthExp, e.WearerId
		}
		level = *strength
		costs, maxed := gdconf.StrengthCosts(weapon, template, property, level+1)
		if maxed {
			if weapon {
				return nil, nil, proto.StatusCode_StatusCode_WeaponMaxStrengthLevel
			}
			return nil, nil, proto.StatusCode_StatusCode_ArmorMaxStrengthLevel
		}
		if costs == nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		_, items, code := p.LifeTransaction(costs, nil, func() { *strength = level + 1; *exp = 0 })
		if code != 1 {
			return nil, nil, code
		}
		p.RecordActivityEvent(123, template, 1)
		if weapon {
			p.RecordActivityEvent(151, template, 1)
		} else {
			p.RecordActivityEvent(149, template, 1)
		}
		return nil, append(items, detail.ItemDetail()), 1
	})
	if status == 1 {
		g.PackNoticeByItems(s, changed)
		if wearer != 0 {
			g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateEquip, wearer)
		}
		level++
	}
	return level, status
}

func (g *Game) WeaponStrength(s *model.Player, msg *alg.GameMsg) {
	id := msg.Body.(*proto.WeaponStrengthReq).WeaponInstanceId
	rsp := &proto.WeaponStrengthRsp{Status: proto.StatusCode_StatusCode_BadReq, WeaponInstanceId: id}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	rsp.StrengthLevel, rsp.Status = g.enhanceEquipment(s, true, id)
	g.mpActionReply(s, msg, rsp)
}
func (g *Game) ArmorStrength(s *model.Player, msg *alg.GameMsg) {
	id := msg.Body.(*proto.ArmorStrengthReq).ArmorInstanceId
	rsp := &proto.ArmorStrengthRsp{Status: proto.StatusCode_StatusCode_BadReq, ArmorInstanceId: id}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	rsp.StrengthLevel, rsp.Status = g.enhanceEquipment(s, false, id)
	g.mpActionReply(s, msg, rsp)
}

func setInscription(p *model.Player, key, id uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	bag := p.GetItemModel()
	w := bag.GetItemWeaponInfo(key)
	if w == nil || w.ItemBaseInfo == nil {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	links := bag.GetItemInscriptionMap()
	old := links[w.Inscription1]
	if w.Inscription1 != 0 && (old == nil || old.ItemBaseInfo == nil || old.WeaponInstanceId != key) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if w.Inscription1 == id {
		return []*proto.ItemDetail{w.ItemDetail()}, nil, 1
	}
	costs := map[uint32]int64{}
	var prior *model.ItemWeaponInfo
	next := links[id]
	if id != 0 {
		if next == nil || next.ItemBaseInfo == nil {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		rule := gdconf.GetInscriptionAllInfo(id)
		if rule == nil || rule.InscriptionInfo == nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		found := false
		for _, t := range rule.InscriptionInfo.InscriptionGroupInfo {
			if t.Level != 1 {
				continue
			}
			if t.NeedGoldCount > 0 {
				costs[101] = int64(t.NeedGoldCount)
			}
			for _, m := range t.InscriptionNeedItem {
				if m.NeedItemID <= 0 || m.ItemCount <= 0 {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				costs[uint32(m.NeedItemID)] += int64(m.ItemCount)
			}
			found = true
			break
		}
		if !found {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if next.WeaponInstanceId != 0 {
			prior = bag.GetItemWeaponInfo(next.WeaponInstanceId)
			if prior == nil || prior.ItemBaseInfo == nil || prior.Inscription1 != id {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
		}
	}
	_, delta, status := p.LifeTransaction(costs, nil, func() {})
	if status != 1 {
		return nil, nil, status
	}
	changes := []*proto.ItemDetail{}
	if prior != nil {
		prior.Inscription1 = 0
		changes = append(changes, prior.ItemDetail())
	}
	if old != nil {
		old.WeaponInstanceId = 0
		changes = append(changes, old.ItemDetail())
	}
	w.Inscription1 = id
	changes = append(changes, w.ItemDetail())
	if next != nil {
		next.WeaponInstanceId = key
		changes = append(changes, next.ItemDetail())
	}
	return changes, append(delta, changes...), 1
}

func (g *Game) updateInscription(s *model.Player, key, id uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	items, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return setInscription(p, key, id)
	})
	if status == 1 && len(changed) > 0 {
		g.PackNoticeByItems(s, changed)
		affected := map[uint32]bool{}
		for _, entry := range items {
			if w := entry.GetMainItem().GetWeapon(); w != nil && w.WearerId != 0 {
				affected[w.WearerId] = true
			}
		}
		if len(affected) > 0 {
			g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateEquip, slices.Sorted(maps.Keys(affected))...)
		}
	}
	return items, status
}

func (g *Game) WeaponInscriptionInlaid(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.WeaponInscriptionInlaidReq)
	rsp := &proto.WeaponInscriptionInlaidRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	if req.InscriptionId == 0 {
		return
	}
	rsp.Items, rsp.Status = g.updateInscription(s, req.WeaponInstanceId, req.InscriptionId)
	for _, entry := range rsp.Items {
		if w := entry.MainItem.GetWeapon(); w != nil {
			rsp.WeaponInstances = append(rsp.WeaponInstances, w)
		}
		if i := entry.MainItem.GetInscription(); i != nil {
			rsp.Inscriptions = append(rsp.Inscriptions, i)
		}
	}
}
func (g *Game) WeaponInscriptionRemove(s *model.Player, msg *alg.GameMsg) {
	id := msg.Body.(*proto.WeaponInscriptionRemoveReq).WeaponInstanceId
	rsp := &proto.WeaponInscriptionRemoveRsp{Status: proto.StatusCode_StatusCode_BadReq, WeaponInstanceId: id}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	_, rsp.Status = g.updateInscription(s, id, 0)
	g.mpActionReply(s, msg, rsp)
}

func (g *Game) PosterStarUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PosterStarUpReq)
	rsp := &proto.PosterStarUpRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	if len(req.CostPosterInstanceId) == 0 || len(req.CostPosterInstanceId) > 1000 {
		return
	}
	key := req.PosterInstanceId
	affected := map[uint32]bool{}
	_, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		bag := p.GetItemModel().GetItemPosterMap()
		target := bag[key]
		if target == nil || target.ItemBaseInfo == nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		stars := gdconf.PosterStars(target.PosterId)
		if !stars[target.Star] {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		maximum := slices.Max(slices.Collect(maps.Keys(stars)))
		if maximum == target.Star {
			return nil, nil, proto.StatusCode_StatusCode_PosterMaxStar
		}
		used := map[uint32]bool{}
		next := uint64(target.Star)
		for _, id := range req.CostPosterInstanceId {
			m := bag[id]
			if id == key || used[id] || m == nil || m.WearerId != 0 || m.PosterId != target.PosterId || !stars[m.Star] {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			used[id] = true
			next += uint64(m.Star)
		}
		for char, actor := range p.GetCharacterModel().CharacterMap {
			if actor == nil {
				continue
			}
			for _, preset := range actor.EquipmentPresetList {
				if preset == nil {
					continue
				}
				for _, slot := range preset.Posters {
					if slot == nil {
						continue
					}
					if used[slot.InstanceId] {
						return nil, nil, proto.StatusCode_StatusCode_BadReq
					}
					if slot.InstanceId == key {
						affected[char] = true
					}
				}
			}
		}
		target.Star = uint32(min(next, uint64(maximum)))
		if !stars[target.Star] {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		for id := range used {
			delete(bag, id)
		}
		p.RecordActivityEvent(160, target.PosterId, 1)
		return nil, []*proto.ItemDetail{target.ItemDetail()}, 1
	})
	rsp.Status = status
	if status == 1 {
		rsp.PosterInstanceId = key
		rsp.Star = s.GetItemModel().GetItemPosterInfo(key).Star
		rsp.CostPosterInstanceId = slices.Clone(req.CostPosterInstanceId)
		g.PackNoticeByItems(s, changed)
		ids := slices.Sorted(maps.Keys(affected))
		for _, id := range ids {
			rsp.Character = append(rsp.Character, s.GetCharacterModel().GetCharacterInfo(id).Character())
		}
		if len(ids) > 0 {
			g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateEquip, ids...)
		}
	}
}
