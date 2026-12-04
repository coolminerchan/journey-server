package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"slices"
)

// The native character page uses HasRewardedIds for tier indices and
// RewardedIdLst for individual objectives. The save keeps these separately.
func characterMedals(p *model.Player, cid uint32) *proto.GetCharacterAchievementListRsp {
	rsp := &proto.GetCharacterAchievementListRsp{CharacterId: cid, Status: proto.StatusCode_StatusCode_CharNotExist}
	c := p.GetCharacterModel().GetCharacterInfo(cid)
	config := gdconf.GetCharacterAll(cid)
	if c == nil || config == nil || config.CharacterInfo == nil {
		return rsp
	}
	rsp.IsUnlockedPayment = c.IsUnlockPayment
	rows, tiers := gdconf.CharacterMedalRules(config)
	progress := c.GetCharacterAchievement()
	rsp.HasRewardedIds = slices.Clone(progress.RewardedIndexLst)
	totals := map[int32]int64{}
	full := map[int32]bool{}
	for _, r := range rows {
		totals[r.ItemID] += int64(r.ItemCount)
	}
	for _, t := range tiers {
		if t.RewardItemID > 0 && int64(t.UnlockItemCount) >= totals[t.UnlockItemID] && slices.Contains(progress.RewardedIndexLst, uint32(t.Num)) {
			full[t.UnlockItemID] = true
		}
	}
	for _, r := range rows {
		id := uint32(r.AchieveID)
		rule := gdconf.GetAchieveConfigure(id)
		if rule == nil || rule.CountParam <= 0 {
			continue
		}
		goal := uint64(rule.CountParam)
		n := max(p.AchievementCount(id), progress.Observed[id])
		if len(rule.Param) == 1 && uint32(rule.Param[0]) == cid {
			switch rule.NewAchieveCondition {
			case 35:
				n = max(n, uint64(c.Level))
			case 87:
				n = max(n, uint64(c.Star))
			case 88:
				n = max(n, min(progress.Observed[id], goal)+min(progress.PartyVictories, goal))
			case 89:
				n = max(n, min(progress.Observed[id], goal)+min(progress.CaptainVictories, goal))
			case 90:
				var reached uint64
				for _, l := range config.LevelRules {
					if l.TopMaxLevel > 0 && uint32(l.TopMaxLevel) <= c.MaxLevel {
						reached++
					}
				}
				n = max(n, reached)
			}
		}
		if slices.Contains(progress.HasRewardedIds, id) || full[r.ItemID] {
			n = goal
			rsp.RewardedIdLst = append(rsp.RewardedIdLst, id)
		}
		rsp.CharacterAchievementLst = append(rsp.CharacterAchievementLst, &proto.Achieve{AchieveId: id, Count: min(n, goal)})
	}
	rsp.Status = 1
	return rsp
}

func (g *Game) GetCharacterAchievementList(s *model.Player, msg *alg.GameMsg) {
	g.send(s, msg.PacketId, characterMedals(s, msg.Body.(*proto.GetCharacterAchievementListReq).CharacterId))
}
func (g *Game) GetCharacterAchievementBadgeAward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetCharacterAchievementBadgeAwardReq)
	rsp := &proto.GetCharacterAchievementBadgeAwardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	id, cid := req.AchievementId, req.CharacterId
	var completed *proto.Achieve
	var delta []*proto.ItemDetail
	rsp.UpdateItems, delta, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		view := characterMedals(p, cid)
		if view.Status != 1 {
			return nil, nil, view.Status
		}
		if slices.Contains(view.RewardedIdLst, id) {
			return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
		}
		for _, r := range view.CharacterAchievementLst {
			if r.AchieveId == id {
				completed = r
				break
			}
		}
		rule := gdconf.GetAchieveConfigure(id)
		if completed == nil || rule == nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if completed.Count < uint64(rule.CountParam) {
			return nil, nil, proto.StatusCode_StatusCode_QuestNotFinish
		}
		rows, _ := gdconf.CharacterMedalRules(gdconf.GetCharacterAll(cid))
		for _, r := range rows {
			if uint32(r.AchieveID) == id {
				return p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: uint32(r.ItemID), ItemNum: int64(r.ItemCount)}}, func(next *model.Player) proto.StatusCode {
					a := next.GetCharacterModel().GetCharacterInfo(cid).GetCharacterAchievement()
					a.HasRewardedIds = append(a.HasRewardedIds, id)
					return 1
				})
			}
		}
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	})
	if rsp.Status == 1 {
		rsp.Achieves = []*proto.Achieve{completed}
		rsp.RewardedAchievementIdLst = characterMedals(s, cid).RewardedIdLst
		g.PackNoticeByItems(s, delta)
	}
}
func (g *Game) GetCharacterAchievementAward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetCharacterAchievementAwardReq)
	cid, key := req.CharacterId, req.RewardIndex
	rsp := &proto.GetCharacterAchievementAwardRsp{Status: proto.StatusCode_StatusCode_BadReq, CharacterId: cid}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	var delta []*proto.ItemDetail
	rsp.Items, delta, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		view := characterMedals(p, cid)
		if view.Status != 1 {
			return nil, nil, view.Status
		}
		rows, tiers := gdconf.CharacterMedalRules(gdconf.GetCharacterAll(cid))
		r := tiers[key]
		if r == nil || r.UnlockItemCount <= 0 || r.RewardItemID <= 0 || r.RewardItemCount <= 0 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		if slices.Contains(view.HasRewardedIds, key) {
			return nil, nil, proto.StatusCode_StatusCode_RepeatGetReward
		}
		if r.NewRewardPriceType != 0 && !view.IsUnlockedPayment {
			return nil, nil, proto.StatusCode_StatusCode_ModuleClose
		}
		var earned int64
		for _, a := range rows {
			if a.ItemID == r.UnlockItemID && slices.Contains(view.RewardedIdLst, uint32(a.AchieveID)) {
				earned += int64(a.ItemCount)
			}
		}
		if wallet := p.GetItemModel().GetItemBaseInfo(uint32(r.UnlockItemID)); wallet != nil {
			earned = max(earned, wallet.Num)
		}
		if earned < int64(r.UnlockItemCount) {
			return nil, nil, proto.StatusCode_StatusCode_QuestNotFinish
		}
		return p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: uint32(r.RewardItemID), ItemNum: int64(r.RewardItemCount)}}, func(next *model.Player) proto.StatusCode {
			a := next.GetCharacterModel().GetCharacterInfo(cid).GetCharacterAchievement()
			a.RewardedIndexLst = append(a.RewardedIndexLst, key)
			return 1
		})
	})
	if rsp.Status == 1 {
		rsp.RewardedIndexLst = characterMedals(s, cid).HasRewardedIds
		g.PackNoticeByItems(s, delta)
	}
}

func (g *Game) GetCharacterAchievementUnlockPayment(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetCharacterAchievementUnlockPaymentReq)
	rsp := &proto.GetCharacterAchievementUnlockPaymentRsp{Status: proto.StatusCode_StatusCode_BadReq, CharacterId: req.CharacterId}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	if r := gdconf.GetCharacterAll(req.CharacterId); r == nil || r.CharacterInfo == nil {
		return
	}
	_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		c := p.GetCharacterModel().GetCharacterInfo(req.CharacterId)
		if c == nil {
			return nil, nil, proto.StatusCode_StatusCode_CharNotExist
		}
		c.IsUnlockPayment = true
		return nil, nil, 1
	})
	rsp.IsUnlock = rsp.Status == 1
}
