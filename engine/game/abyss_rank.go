package game

import (
	"encoding/json"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"slices"
	"sort"
	"time"
)

type rankSnapshots struct {
	Source []byte `json:"abyss"`
	Local  []byte `json:"localAbyss"`
}
type rankCacheEntry struct {
	Modified time.Time
	Seals    map[uint32]*proto.AbyssSeasonInfo
}

// Rankings use recorded clears. A manual, untimed progression correction may
// unlock future floors for its owner but cannot supply a competitive time.
func rankSeasons(h *rankSnapshots) map[uint32]*proto.AbyssSeasonInfo {
	if h == nil || len(h.Source)+len(h.Local) == 0 {
		return nil
	}
	p := &model.Player{GameplayProgress: &model.GameplayProgress{Abyss: h.Source, LocalAbyss: h.Local}}
	return p.AbyssResponse(time.Now()).AbyssInfo.SeasonInfo
}
func (g *Game) rankedSeasons(s *model.Player, row db.RankCandidate) (map[uint32]*proto.AbyssSeasonInfo, error) {
	live := g.GetUser(row.UserId)
	if row.UserId == s.UserId {
		live = s
	}
	if live != nil {
		h := live.GameplayProgress
		if h == nil {
			return nil, nil
		}
		return rankSeasons(&rankSnapshots{h.Abyss, h.LocalAbyss}), nil
	}
	if cached, ok := g.rankSeasonsCache[row.UserId]; ok && cached.Modified.Equal(row.UpdatedAt) {
		return cached.Seals, nil
	}
	body, e := db.ReadOFGameBin(row.UserId)
	if e != nil || len(body) == 0 {
		return nil, e
	}
	var slim struct {
		Progress *rankSnapshots `json:"gameplayProgress"`
	}
	if e = json.Unmarshal(body, &slim); e != nil {
		return nil, e
	}
	seasons := rankSeasons(slim.Progress)
	if g.rankSeasonsCache == nil {
		g.rankSeasonsCache = map[uint32]rankCacheEntry{}
	}
	g.rankSeasonsCache[row.UserId] = rankCacheEntry{row.UpdatedAt, seasons}
	return seasons, nil
}
func abyssStages(season uint32, mode proto.AbyssRankType) (ids []uint32, scheduled bool) {
	if season == 0 || mode < 0 || mode > 3 {
		return
	}
	c := gdconf.GetProgressionCatalog()
	if c == nil || c.Abyss == nil {
		return
	}
	for _, s := range c.Abyss.GetAbyssSeason().GetDatas() {
		if s.ID != int32(season) {
			continue
		}
		for _, g := range c.Abyss.GetAbyssStage().GetDatas() {
			if g.ID == s.SeasonStage {
				for _, stage := range g.AbyssStageGroupInfo {
					if stage.DungeonID > 0 && stage.IsChallengeDungeon == (mode == 3) {
						ids = append(ids, uint32(stage.DungeonID))
					}
				}
				break
			}
		}
		return ids, s.StartTime != ""
	}
	return
}
func abyssRankTime(season *proto.AbyssSeasonInfo, ids []uint32, mode proto.AbyssRankType) (int, uint32) {
	var total uint64
	done := 0
	rows := season.GetDungeonInfo()
	if mode == 1 {
		rows = season.GetDungeonInfo50()
	} else if mode == 2 {
		rows = season.GetDungeonInfo0()
	}
	for _, id := range ids {
		v := rows[id]
		if v != nil && v.DungeonId == id && v.FinishTime >= 100 && v.IsChallenge == (mode == 3) {
			total += uint64(v.FinishTime)
			done++
		}
	}
	return done, uint32(min(total, uint64(math.MaxUint32)))
}

type abyssRankRow struct {
	id     uint32
	done   int
	total  uint32
	season *proto.AbyssSeasonInfo
}

func (g *Game) abyssRank(s *model.Player, id uint32, mode proto.AbyssRankType, friends bool) ([]abyssRankRow, proto.StatusCode) {
	ids, seasonal := abyssStages(id, mode)
	if len(ids) == 0 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if !friends && !seasonal {
		return nil, 1
	}
	var filter []uint32
	if friends {
		var e error
		filter, e = db.MutualFriendIDs(s.UserId)
		if e != nil {
			return nil, proto.StatusCode_StatusCode_SysErr
		}
		filter = append(filter, s.UserId)
	}
	candidates, e := db.RankCandidates(filter)
	if e != nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	var rows []abyssRankRow
	for _, candidate := range candidates {
		if candidate.HideValue&uint32(proto.HideType_HideType_AbyssRankType) != 0 && (!friends || candidate.UserId != s.UserId) {
			continue
		}
		seasons, e := g.rankedSeasons(s, candidate)
		if e != nil {
			return nil, proto.StatusCode_StatusCode_SysErr
		}
		season := seasons[id]
		if season == nil {
			continue
		}
		count, total := abyssRankTime(season, ids, mode)
		if count == len(ids) || friends && count > 0 {
			rows = append(rows, abyssRankRow{candidate.UserId, count, total, season})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.done != b.done {
			return a.done > b.done
		}
		if a.total != b.total {
			return a.total < b.total
		}
		return a.id < b.id
	})
	if !friends && len(rows) > 50 {
		rows = slices.Clip(rows[:50])
	}
	return rows, 1
}
func (g *Game) AbyssAllServerRank(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbyssAllServerRankReq)
	rows, code := g.abyssRank(s, req.SeasonId, req.BonusType, false)
	r := &proto.AbyssAllServerRankRsp{Status: code}
	for _, v := range rows {
		if b, ok := db.GetGameBasic(v.id); ok {
			r.RankList = append(r.RankList, &proto.AbyssAllServerRankInfo{SeasonId: req.SeasonId, TotalTime: v.total, PlayerInfo: g.PlayerBriefInfo(b)})
		}
	}
	g.send(s, msg.PacketId, r)
}
func (g *Game) AbyssFriendRank(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AbyssFriendRankReq)
	rows, code := g.abyssRank(s, req.SeasonId, 0, true)
	r := &proto.AbyssFriendRankRsp{Status: code}
	for _, v := range rows {
		if b, ok := db.GetGameBasic(v.id); ok {
			r.RankList = append(r.RankList, &proto.AbyssFriendRankInfo{PlayerInfo: g.PlayerBriefInfo(b), AbyssInfo: v.season})
		}
	}
	g.send(s, msg.PacketId, r)
}
