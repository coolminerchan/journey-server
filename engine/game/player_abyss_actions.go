package game

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) AbyssTeamUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbyssTeamUpdateReq)
	rsp := &proto.AbyssTeamUpdateRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if gdconf.AbyssSeasonForDungeon(req.DungeonId, time.Now()) == 0 || req.TeamIndex > 1 || req.AbyssTeam == nil || req.BonusType < 0 || req.BonusType > 3 {
		return
	}
	if run := s.DungeonRun; run != nil && !run.Exited && run.Started > 0 {
		return
	}
	seen := map[uint32]bool{}
	n := 0
	for _, id := range []uint32{req.AbyssTeam.Char1, req.AbyssTeam.Char2, req.AbyssTeam.Char3} {
		if id == 0 {
			continue
		}
		if seen[id] || s.GetCharacterModel().GetCharacterMap()[id] == nil {
			return
		}
		seen[id] = true
		n++
	}
	if n == 0 {
		return
	}
	h := s.GameplayState()
	if h.AbyssTeams == nil {
		h.AbyssTeams = map[uint32][]*proto.Team{}
	}
	teams := h.AbyssTeams[req.DungeonId]
	for len(teams) <= int(req.TeamIndex) {
		teams = append(teams, nil)
	}
	for i, team := range teams {
		if i == int(req.TeamIndex) || team == nil {
			continue
		}
		for _, id := range []uint32{team.Char1, team.Char2, team.Char3} {
			if id != 0 && seen[id] {
				return
			}
		}
	}
	teams[req.TeamIndex] = pb.Clone(req.AbyssTeam).(*proto.Team)
	h.AbyssTeams[req.DungeonId] = teams
	h.AbyssBonus = req.BonusType
	rsp.Status = 1
	s.SetActiveTime()
}
func (g *Game) AbyssTeamSwitch(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbyssTeamSwitchReq)
	rsp := &proto.AbyssTeamSwitchRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	sp, sd, run := g.dungeonContext(s)
	if run == nil || gdconf.AbyssSeasonForDungeon(run.ID, time.Now()) == 0 || req.BonusType != run.AbyssBonus {
		return
	}
	h := s.GameplayState()
	teams := h.AbyssTeams[run.ID]
	if len(teams) < 2 || teams[0] == nil || teams[1] == nil {
		return
	}
	h.AbyssTeamIndex = (h.AbyssTeamIndex + 1) % uint32(len(teams))
	next := teams[h.AbyssTeamIndex]
	sd.Info.TeamInfo = model.TeamInfo{Char1: next.Char1, Char2: next.Char2, Char3: next.Char3}
	sp.CurScene.SetTeam(sd.Info.TeamInfo)
	rsp.Team = sd.GetPbSceneTeam()
	rsp.Status = 1
	s.SetActiveTime()
}
func (g *Game) AbyssQuestReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbyssQuestRewardReq)
	rsp := &proto.AbyssQuestRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	catalog := gdconf.GetProgressionCatalog()
	if catalog == nil {
		return
	}
	var group int32
	for _, season := range catalog.Abyss.GetAbyssSeason().GetDatas() {
		if uint32(season.ID) == req.SeasonId {
			group = season.SeasonAchieve
		}
	}
	var reward uint32
	for _, row := range catalog.Abyss.GetSeasonAchieve().GetDatas() {
		if row.ID == group {
			for _, task := range row.SeasonAchieveGroupInfo {
				if uint32(task.AchieveID) == req.ConditionId {
					reward = uint32(task.RewardID)
				}
			}
		}
	}
	if reward == 0 {
		return
	}
	key := fmt.Sprintf("%d:%d", req.SeasonId, req.ConditionId)
	if s.GameplayState().AbyssClaims[key] {
		rsp.Status = proto.StatusCode_StatusCode_AlreadyGotReward
		return
	}
	condition := gdconf.GetAchieveConfigure(req.ConditionId)
	if condition == nil || condition.CountParam <= 0 {
		return
	}
	current := s.AbyssResponse(time.Now()).AbyssInfo.SeasonInfo[req.SeasonId]
	if current == nil {
		return
	}
	// The old archive has no verified season-award receipt. Claim only a
	// threshold first reached by a new, verified instance completion.
	var source proto.AbyssInfoRsp
	pb.Unmarshal(s.GameplayState().Abyss, &source)
	prior := source.GetAbyssInfo().GetSeasonInfo()[req.SeasonId]
	count := func(row *proto.AbyssSeasonInfo) uint64 {
		if row == nil {
			return 0
		}
		set := map[uint32]bool{}
		for _, m := range []map[uint32]*proto.AbyssDungeonInfo{row.DungeonInfo, row.DungeonInfo50, row.DungeonInfo0} {
			for id, v := range m {
				if v.FinishTime > 0 {
					set[id] = true
				}
			}
		}
		if condition.NewAchieveCondition == 6 {
			for _, id := range condition.Param {
				if !set[uint32(id)] {
					return 0
				}
			}
			return 1
		}
		return uint64(len(set))
	}
	if condition.NewAchieveCondition != 6 && condition.NewAchieveCondition != 59 {
		rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		return
	}
	threshold := uint64(condition.CountParam)
	if count(prior) >= threshold {
		rsp.Status = proto.StatusCode_StatusCode_ModuleClose
		return
	}
	if count(current) < threshold {
		return
	}
	rewards, ok := progressReward(reward, progressLevel(s))
	if !ok {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	var changed []*proto.ItemDetail
	rsp.Rewards, changed, rsp.Status = s.ActivityTransaction(nil, rewards, func(p *model.Player) proto.StatusCode {
		h := p.GameplayState()
		if h.AbyssClaims == nil {
			h.AbyssClaims = map[string]bool{}
		}
		h.AbyssClaims[key] = true
		return 1
	})
	if rsp.Status == 1 {
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}
}
