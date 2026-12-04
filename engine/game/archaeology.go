package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"maps"
	"math/rand/v2"
	"slices"
)

func hasExhibitReceipt(a *model.ArchaeologyState, kind proto.EArchaeologyType, r gdconf.Exhibit) bool {
	return a.Illustrations[kind][r.ID] || a.Illustrations[kind][r.ItemID]
}
func archaeologyProgress(s *model.Player, kind proto.EArchaeologyType) *proto.TreasureAchieve {
	c := gdconf.GetArchaeology()
	a := s.ArchaeologyState()
	var found uint64
	for _, r := range c.Exhibits[kind] {
		if hasExhibitReceipt(a, kind, r) || s.ExhibitDiscovered(r.ItemID) {
			found++
		}
	}
	out := &proto.TreasureAchieve{AchieveType: kind}
	for _, goal := range c.Goals[kind] {
		rule := gdconf.GetAchieveConfigure(goal.AchieveID)
		if rule == nil || rule.CountParam <= 0 {
			continue
		}
		n := min(max(a.Counts[goal.AchieveID], found), uint64(rule.CountParam))
		if a.Milestones[goal.AchieveID] {
			n = uint64(rule.CountParam)
			out.RewardedTreasureAchieveIdLst = append(out.RewardedTreasureAchieveIdLst, goal.AchieveID)
		}
		out.TreasureAchieve_ = append(out.TreasureAchieve_, &proto.Achieve{AchieveId: goal.AchieveID, Count: n})
	}
	return out
}

func (g *Game) TreasureIllustrationInfo(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.TreasureIllustrationInfoRsp{Status: 1}
	defer g.send(s, msg.PacketId, rsp)
	c := gdconf.GetArchaeology()
	if c == nil {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	a := s.ArchaeologyState()
	for _, kind := range slices.Sorted(maps.Keys(c.Exhibits)) {
		rsp.Achieves = append(rsp.Achieves, archaeologyProgress(s, kind))
		var dest *[]uint32
		switch kind {
		case 0:
			dest = &rsp.BookReward
		case 1:
			dest = &rsp.TreasureReward
		case 2:
			dest = &rsp.UtensilReward
		case 4:
			dest = &rsp.ShovelReward
		}
		if dest != nil {
			for _, r := range c.Exhibits[kind] {
				if hasExhibitReceipt(a, kind, r) {
					*dest = append(*dest, r.ID)
				}
			}
		}
	}
}
func (g *Game) TreasureIllustrationReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TreasureIllustrationRewardReq)
	rsp := &proto.TreasureIllustrationRewardRsp{Status: proto.StatusCode_StatusCode_BadReq, Id: req.Id, ArchaeologyType: req.ArchaeologyType}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	catalog := gdconf.GetArchaeology()
	if catalog == nil {
		return
	}
	for _, r := range catalog.Exhibits[req.ArchaeologyType] {
		if r.ID != req.Id && r.ItemID != req.Id {
			continue
		}
		var changed []*proto.ItemDetail
		rsp.Rewards, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			a := p.ArchaeologyState()
			if hasExhibitReceipt(a, req.ArchaeologyType, r) {
				return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
			}
			if !p.ExhibitDiscovered(r.ItemID) {
				return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
			}
			rewards, ok := questRewardPool(r.CollectionID, progressLevel(p))
			if !ok {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			return p.ActivityTransaction(nil, rewards, func(next *model.Player) proto.StatusCode {
				a := next.ArchaeologyState()
				if a.Illustrations[req.ArchaeologyType] == nil {
					a.Illustrations[req.ArchaeologyType] = map[uint32]bool{}
				}
				a.Illustrations[req.ArchaeologyType][r.ID] = true
				a.Discovered[r.ItemID] = true
				return 1
			})
		})
		if rsp.Status == 1 {
			g.PackNoticeByItems(s, changed)
		}
		return
	}
}
func (g *Game) GetTreasureAchieveReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetTreasureAchieveRewardReq)
	rsp := &proto.GetTreasureAchieveRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	c := gdconf.GetArchaeology()
	if c == nil {
		return
	}
	for _, goal := range c.Goals[req.ArchaeologyType] {
		if goal.AchieveID != req.AchieveId {
			continue
		}
		var changed []*proto.ItemDetail
		rsp.Items, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			if p.ArchaeologyState().Milestones[goal.AchieveID] {
				return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
			}
			progress := archaeologyProgress(p, req.ArchaeologyType)
			rule := gdconf.GetAchieveConfigure(goal.AchieveID)
			if rule == nil || rule.CountParam <= 0 {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			for _, v := range progress.TreasureAchieve_ {
				if v.AchieveId == goal.AchieveID && v.Count >= uint64(rule.CountParam) {
					rewards, ok := questRewardPool(goal.RewardID, progressLevel(p))
					if !ok {
						return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
					}
					return p.ActivityTransaction(nil, rewards, func(next *model.Player) proto.StatusCode {
						next.ArchaeologyState().Milestones[goal.AchieveID] = true
						return 1
					})
				}
			}
			return nil, nil, proto.StatusCode_StatusCode_QuestNotFinish
		})
		if rsp.Status == 1 {
			rsp.RewardedAchieveIds = slices.Sorted(maps.Keys(s.ArchaeologyState().Milestones))
			g.PackNoticeByItems(s, changed)
		}
		return
	}
}

func digReward(pool, level uint32) (gdconf.ActivityReward, bool) {
	candidates := gdconf.GetRewardItemPoolByRewardId(pool)
	eligible := candidates[:0]
	for _, r := range candidates {
		if r != nil && r.ItemID > 0 && gdconf.GetItemConfigure(uint32(r.ItemID)) != nil && r.ItemMinCount > 0 && r.ItemMaxCount >= r.ItemMinCount && len(r.NeedItems) == 0 && r.MinLevelLimit <= int32(level) && (r.MaxLevelLimit == 0 || r.MaxLevelLimit >= int32(level)) {
			eligible = append(eligible, r)
		}
	}
	if len(eligible) == 0 {
		return gdconf.ActivityReward{}, false
	}
	r := eligible[rand.IntN(len(eligible))]
	n := int64(r.ItemMinCount) + rand.Int64N(int64(r.ItemMaxCount-r.ItemMinCount)+1)
	return gdconf.ActivityReward{ItemID: uint32(r.ItemID), ItemNum: n}, true
}
func (g *Game) TreasureDig(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.TreasureDigReq)
	rsp := &proto.TreasureDigRsp{Status: proto.StatusCode_StatusCode_BadReq, TreasureId: req.TreasureId}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	scene := g.worldHistoryScene(s)
	if !gdconf.IsWorldScene(scene) {
		return
	}
	player := g.getWordInfo().getScenePlayer(s).CurScene.(*model.ScenePlayerInfo)
	var changed []*proto.ItemDetail
	success := false
	rsp.Rewards, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		m := p.GetItemModel().TreasureMaps[req.TreasureId]
		if m == nil {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		conf := gdconf.GetSceneInfo(scene)
		if m.SceneId != scene || conf == nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		spot, ok := conf.DigSitesByPoint[[2]uint32{m.GatherPointIndex, m.LifeGatherPointIndex}]
		if !ok || spot.Group != m.GatherPointIndex || !spot.Contains(player.Pos) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		team := p.GetTeamModel().GetTeamInfo()
		if team == nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		actor := p.GetCharacterModel().GetCharacterInfo(team.Char1)
		if actor == nil || actor.CharacterAppearance == nil {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		tool := p.GetItemModel().GetItemWeaponInfo(actor.CharacterAppearance.ShovelInstanceId)
		if tool == nil || tool.Durability == 0 {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		rate := gdconf.GetArchaeology().Shovels[tool.WeaponId]
		if rate == 0 || rate > 1000 {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		var candidates []uint32
		switch m.ItemId {
		case 5070001:
			candidates = []uint32{7000030, 7000040, 7000050, 7000060}
		case 5070002:
			candidates = []uint32{7000080, 7000090, 7000100}
		default:
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		success = rand.IntN(1000) < int(rate)
		pool := uint32(7000010)
		if success {
			pool = candidates[rand.IntN(len(candidates))]
		}
		reward, ok := digReward(pool, progressLevel(p))
		if !ok {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		grant, delta, status := p.ActivityTransaction(nil, []gdconf.ActivityReward{reward}, func(next *model.Player) proto.StatusCode {
			next.RecordExhibit(m.ItemId)
			delete(next.GetItemModel().TreasureMaps, req.TreasureId)
			return 1
		})
		if status != 1 {
			return nil, nil, status
		}
		maps, code := p.PrepareTreasureMaps()
		return grant, append(delta, maps...), code
	})
	if rsp.Status == 1 {
		rsp.Success = success
		g.PackNoticeByItems(s, changed)
	}
}
