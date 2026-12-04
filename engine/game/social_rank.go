package game

import (
	"encoding/json"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"maps"
	"slices"
	"sort"
)

type socialScores struct {
	Boss     map[uint32]*model.BossSeasonRecord `json:"bossRush"`
	Captured struct {
		World *struct {
			SelfChallenge map[uint32]*proto.PlayerChallengeInfo `json:"selfChallenge"`
		} `json:"world"`
	} `json:"capturedProgress"`
}

func (g *Game) socialScores(s *model.Player, id uint32) (socialScores, bool) {
	var score socialScores
	live := g.GetUser(id)
	if id == s.UserId {
		live = s
	}
	if live != nil {
		score.Boss = live.BossRush
		if live.Progress != nil && live.Progress.World != nil {
			score.Captured.World = &struct {
				SelfChallenge map[uint32]*proto.PlayerChallengeInfo `json:"selfChallenge"`
			}{live.Progress.World.SelfChallenge}
		}
		return score, true
	}
	raw, err := db.ReadOFGameBin(id)
	if err != nil || len(raw) == 0 {
		return score, false
	}
	err = json.Unmarshal(raw, &score)
	return score, err == nil
}
func (g *Game) BossRushFriendRank(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BossRushFriendRankReq)
	r := &proto.BossRushFriendRankRsp{Status: proto.StatusCode_StatusCode_BadReq, SeasonId: req.SeasonId}
	defer g.send(s, msg.PacketId, r)
	catalog := gdconf.GetActivityCatalog()
	if catalog == nil || catalog.BossSeasons[req.SeasonId] == nil {
		return
	}
	friends, e := db.MutualFriendIDs(s.UserId)
	if e != nil {
		r.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	for _, id := range append(friends, s.UserId) {
		scores, ok := g.socialScores(s, id)
		if !ok {
			continue
		}
		best := scores.Boss[req.SeasonId]
		if best == nil || best.Info == nil || best.Info.BestTotalScore == 0 {
			continue
		}
		basic, ok := db.GetGameBasic(id)
		if !ok {
			continue
		}
		r.RankInfo = append(r.RankInfo, &proto.BossRushFriendRankInfo{PlayerInfo: g.PlayerBriefInfo(basic), RankInfo: &proto.BossRushRankInfo{PlayerId: id, Score: best.Info.BestTotalScore}})
	}
	sort.Slice(r.RankInfo, func(i, j int) bool {
		a, b := r.RankInfo[i].RankInfo, r.RankInfo[j].RankInfo
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		return a.PlayerId < b.PlayerId
	})
	for n, row := range r.RankInfo {
		row.RankInfo.RankRatio = uint32(n * 10000 / len(r.RankInfo))
	}
	r.Status = 1
}
func (g *Game) BossRushFriendDetail(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BossRushFriendDetailReq)
	id := req.PlayerId
	if id == 0 {
		id = s.UserId
	}
	r := &proto.BossRushFriendDetailRsp{Status: proto.StatusCode_StatusCode_BadReq, PlayerId: id}
	defer g.send(s, msg.PacketId, r)
	if id != s.UserId {
		friends, e := db.MutualFriendIDs(s.UserId)
		if e != nil || !slices.Contains(friends, id) {
			return
		}
	}
	data, ok := g.socialScores(s, id)
	if !ok {
		return
	}
	for _, season := range slices.Sorted(maps.Keys(data.Boss)) {
		v := data.Boss[season]
		if v != nil && v.Info != nil && v.Info.BestTotalScore > 0 {
			r.Details = append(r.Details, v.Detail())
		}
	}
	r.Status = 1
}
func (g *Game) ChallengeFriendRank(s *model.Player, msg *alg.GameMsg) {
	r := &proto.ChallengeFriendRankRsp{Status: 1, SelfChallenge: &proto.PlayerChallengeCache{PlayerId: s.UserId}}
	defer g.send(s, msg.PacketId, r)
	scene := g.worldHistoryScene(s)
	catalog := gdconf.GetPreservedWorld()
	if catalog == nil {
		return
	}
	friends, e := db.MutualFriendIDs(s.UserId)
	if e != nil {
		r.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	for _, id := range append(friends, s.UserId) {
		scores, ok := g.socialScores(s, id)
		if !ok || scores.Captured.World == nil {
			continue
		}
		row := &proto.PlayerChallengeCache{PlayerId: id}
		for _, entry := range scores.Captured.World.SelfChallenge {
			if entry != nil && entry.UseTime > 0 && scene != 0 && catalog.Challenges[entry.ChallengeId].SceneID == scene {
				row.ChallengeInfos = append(row.ChallengeInfos, entry)
			}
		}
		sort.Slice(row.ChallengeInfos, func(i, j int) bool { return row.ChallengeInfos[i].ChallengeId < row.ChallengeInfos[j].ChallengeId })
		if id == s.UserId {
			r.SelfChallenge = row
			continue
		}
		if len(row.ChallengeInfos) > 0 {
			if basic, ok := db.GetGameBasic(id); ok {
				r.RankInfo = append(r.RankInfo, &proto.ChallengeFriendRankInfo{PlayerInfo: g.PlayerBriefInfo(basic), Challenge: row})
			}
		}
	}
}
