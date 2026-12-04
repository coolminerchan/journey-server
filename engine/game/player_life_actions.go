package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
	"time"
)

func (g *Game) settleLife(s *model.Player) {
	if len(s.LifeStudies) == 0 {
		return
	}
	before := map[proto.LifeType]*proto.GetLifeInfoRsp{}
	for kind := range s.LifeStudies {
		before[proto.LifeType(kind)] = s.GetLifeInfo(proto.LifeType(kind))
	}
	for _, skill := range s.FinishLifeStudies(time.Now()) {
		if sp := g.getWordInfo().getScenePlayer(s); sp != nil {
			sp.refreshLikeLimit()
		}
		g.send(s, 0, &proto.LifeSkillLevelUpNotice{Status: 1, LifeSkills: []*proto.LifeSkill{skill}})
		life := s.GetLifeInfo(skill.LifeType)
		if delta := model.LifeProgressDelta(before[skill.LifeType], life); delta != nil {
			g.send(s, 0, &proto.LifeAchieveNotice{Status: 1, LifeAchieves: []*proto.LifeAchieve{delta}})
		}
		g.send(s, 0, &proto.LifeProficiencyNotice{Status: 1, LifeProficiency: &proto.LifeProficiency{LifeType: skill.LifeType, ProficiencyValue: life.LifeBaseInfo.ProficiencyValue}})
	}
}
func (g *Game) LifeLeveUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.LifeLeveUpReq)
	rsp := &proto.LifeLeveUpRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	g.settleLife(s)
	cfg := gdconf.GetLifeConfig(req.LifeType)
	var items []*proto.ItemDetail
	if cfg != nil {
		rsp.LifeBaseInfo, items, rsp.Status = s.UpgradeLife(req.LifeType, cfg)
	}
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		g.send(s, 0, &proto.PackNotice{Status: 1, Items: items})
	}
}
func (g *Game) LifeSkillLevelUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.LifeSkillLevelUpReq)
	rsp := &proto.LifeSkillLevelUpRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == 1 {
			g.send(s, 0, &proto.PackNotice{Status: 1, Items: rsp.Items})
		}
	}()
	g.settleLife(s)
	// The client carries a force-study flag, but no verified rush/cancel price
	// contract is available. Reject it explicitly instead of inventing a charge.
	if req.IsForceStudy {
		rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		return
	}
	cfg := gdconf.GetLifeConfig(req.LifeType)
	if cfg == nil || len(cfg.Skills[req.SkillId]) == 0 {
		return
	}
	var current uint32
	for _, skill := range s.GetLifeInfo(req.LifeType).GetLifeSkill().GetLifeSkillInfo() {
		if skill.SkillId == req.SkillId {
			current = skill.Lv
			break
		}
	}
	next := cfg.Skills[req.SkillId][current+1]
	if next == nil {
		rsp.Status = proto.StatusCode_StatusCode_LifeSkillMaxLv
		return
	}
	costs := map[uint32]int64{}
	add := func(id uint32, n int64) bool {
		if id == 0 || n < 0 || n > math.MaxInt32 || costs[id] > math.MaxInt32-n {
			return false
		}
		if n > 0 {
			costs[id] += n
		}
		return true
	}
	if !add(next.NeedCurrencyID, next.NeedCurrencyCount) {
		return
	}
	for _, material := range next.Materials() {
		if !add(material.NeedItemID, material.NeedItemCount) {
			return
		}
	}
	rsp.LifeSkills, rsp.Items, rsp.Status = s.BeginLifeStudy(req.LifeType, req.SkillId, next, time.Now(), costs)
}
func (g *Game) GetLifeAchievementReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetLifeAchievementRewardReq)
	rsp := &proto.GetLifeAchievementRewardRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == 1 {
			g.send(s, 0, &proto.PackNotice{Status: 1, Items: changed})
			life := s.GetLifeInfo(req.LifeType)
			g.send(s, 0, &proto.LifeAchieveNotice{Status: 1, LifeAchieves: []*proto.LifeAchieve{{LifeType: req.LifeType, RewardedLifeAchieveIdLst: life.GetLifeAchieve().GetRewardedLifeAchieveIdLst()}}})
		}
	}()
	cfg := gdconf.GetLifeConfig(req.LifeType)
	if cfg == nil {
		return
	}
	reward, ok := cfg.Rewards[req.AchieveId]
	if !ok {
		return
	}
	achieve := gdconf.GetAchieveConfigure(req.AchieveId)
	pool := gdconf.GetRewardPool(reward.RewardID)
	if achieve == nil || achieve.CountParam <= 0 || pool == nil {
		return
	}
	basic, ok := db.GetGameBasic(s.UserId)
	if !ok {
		return
	}
	rewards := []model.LifeBalance{}
	for _, group := range pool.RewardPoolGroup {
		sub := gdconf.GetRewardItemPool(uint32(group.RewardPoolGroupID))
		if sub == nil {
			return
		}
		for _, r := range sub.RewardItemPoolGroup {
			if basic.Level < uint32(r.MinLevelLimit) || basic.Level > uint32(r.MaxLevelLimit) {
				continue
			}
			if r.ItemID <= 0 || r.ItemMinCount <= 0 || r.ItemMaxCount < r.ItemMinCount || len(r.NeedItems) > 0 {
				return
			}
			item := gdconf.GetItemConfigure(uint32(r.ItemID))
			if item == nil {
				return
			}
			tag := proto.EBagItemTag(item.NewBagItemTag)
			if tag != proto.EBagItemTag_EBagItemTag_Currency && tag != proto.EBagItemTag_EBagItemTag_AbilityItem {
				rsp.Status = proto.StatusCode_StatusCode_ModuleClose
				return
			}
			if tag == proto.EBagItemTag_EBagItemTag_AbilityItem && gdconf.GetPlayerAbilityConfigure(r.ItemID) == nil && gdconf.GetAbilityByItemId(uint32(r.ItemID)) == nil {
				return
			}
			amount := int64(r.ItemMinCount)
			if r.ItemMaxCount > r.ItemMinCount {
				amount += rand.Int64N(int64(r.ItemMaxCount) - amount + 1)
			}
			// Permanent stat tokens are cumulative: different achievements
			// intentionally grant the same token again. The achievement receipt
			// prevents duplicate claiming, not a one-item inventory cap.
			rewards = append(rewards, model.LifeBalance{ID: uint32(r.ItemID), Count: amount, Tag: tag})
		}
	}
	if len(rewards) == 0 {
		return
	}
	ach, granted, items, status := s.ClaimLifeReward(req.LifeType, req.AchieveId, uint64(achieve.CountParam), rewards)
	rsp.Status = status
	if status == 1 {
		rsp.Items = granted
		rsp.RewardedAchieveIds = ach.RewardedLifeAchieveIdLst
		changed = items
	}
}
