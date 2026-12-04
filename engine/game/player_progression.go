package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"slices"
)

func achievementFinished(s *model.Player, id uint32) bool {
	c := gdconf.GetProgressionCatalog()
	if c == nil || c.TaskGroups[id] == 0 {
		return false
	}
	cfg := gdconf.GetAchieveConfigure(id)
	if cfg != nil && cfg.CountParam > 0 && s.AchievementCount(id) >= uint64(cfg.CountParam) {
		return true
	}
	group := s.AchievementGroup(c.TaskGroups[id])
	for _, row := range group.FinishAchieveLst {
		if row.AchieveId == id {
			return true
		}
	}
	return false
}
func progressReward(id, level uint32) ([]gdconf.ActivityReward, bool) {
	specs, ok := rewardPoolSpecs(id, level)
	if !ok {
		return nil, false
	}
	out := []gdconf.ActivityReward{}
	for _, r := range specs {
		n := r.Min
		if r.Max > r.Min {
			n += rand.Int64N(r.Max - r.Min + 1)
		}
		out = append(out, gdconf.ActivityReward{ItemID: r.ItemID, ItemNum: n})
	}
	return out, len(out) > 0
}
func (g *Game) GetOneAchieveAward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetOneAchieveAwardReq)
	rsp := &proto.GetOneAchieveAwardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	c := gdconf.GetProgressionCatalog()
	if c == nil || !achievementFinished(s, req.AchieveId) {
		return
	}
	if slices.Contains(s.AchievementGroup(c.TaskGroups[req.AchieveId]).RewardedAchieveIdLst, req.AchieveId) {
		rsp.Status = proto.StatusCode_StatusCode_AlreadyGotReward
		return
	}
	var reward uint32
	for _, row := range c.Tasks[c.TaskGroups[req.AchieveId]] {
		if uint32(row.AchieveConditionID) == req.AchieveId {
			reward = uint32(row.RewardID)
		}
	}
	rewards, ok := progressReward(reward, progressLevel(s))
	if !ok {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	var changed []*proto.ItemDetail
	rsp.Rewards, changed, rsp.Status = s.QuestRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if slices.Contains(staged.AchievementGroup(c.TaskGroups[req.AchieveId]).RewardedAchieveIdLst, req.AchieveId) {
			return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
		}
		return staged.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
			p.GameplayState().Claims = append(p.GameplayState().Claims, req.AchieveId)
			return 1
		})
	})
	if rsp.Status == 1 {
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}
}
func (g *Game) GetAchieveGroupAward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetAchieveGroupAwardReq)
	rsp := &proto.GetAchieveGroupAwardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	c := gdconf.GetProgressionCatalog()
	if c == nil || c.Groups[req.GroupId] == nil {
		return
	}
	if slices.Contains(s.GameplayState().RewardedGroups, req.GroupId) {
		rsp.Status = proto.StatusCode_StatusCode_AlreadyGotReward
		return
	}
	if len(c.Tasks[req.GroupId]) == 0 {
		return
	}
	for _, row := range c.Tasks[req.GroupId] {
		if !achievementFinished(s, uint32(row.AchieveConditionID)) {
			return
		}
	}
	rewards, ok := progressReward(uint32(c.Groups[req.GroupId].RewardID), progressLevel(s))
	if !ok {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	var changed []*proto.ItemDetail
	rsp.Rewards, changed, rsp.Status = s.QuestRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if slices.Contains(staged.GameplayState().RewardedGroups, req.GroupId) {
			return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
		}
		return staged.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
			p.GameplayState().RewardedGroups = append(p.GameplayState().RewardedGroups, req.GroupId)
			return 1
		})
	})
	if rsp.Status == 1 {
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}
}
func progressLevel(s *model.Player) uint32 {
	level, e := equipmentRewardPlayerLevel(s)
	if e != nil {
		return 1
	}
	return level
}

func (g *Game) globalAchievementNotice(s *model.Player) {
	if len(s.AchievementDirty) == 0 {
		return
	}
	notice := &proto.AchieveNotice{Status: 1}
	for id := range s.AchievementDirty {
		// AchieveNotice has no rewarded-ID field. The native consumer calls
		// UpdateAchieveQuestProgress(count, false), which would turn a paid
		// achievement back into a claimable one. Full group responses retain
		// its counters, completion date and authoritative rewarded-ID list.
		if c := gdconf.GetProgressionCatalog(); c != nil && c.TaskGroups[id] != 0 && slices.Contains(s.AchievementGroup(c.TaskGroups[id]).RewardedAchieveIdLst, id) {
			continue
		}
		notice.Achieves = append(notice.Achieves, &proto.Achieve{AchieveId: id, Count: s.AchievementCount(id)})
	}
	s.AchievementDirty = nil
	if len(notice.Achieves) > 0 {
		g.send(s, 0, notice)
	}
}
