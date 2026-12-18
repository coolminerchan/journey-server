package game

import (
	"fmt"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Only imported history and a settled local run can contribute. Manual
// progression corrections, a team selection and a first entry are not wins.
type journeyAbyssScore struct {
	best  map[uint32]uint32
	stars uint64
}

func journeyAbyssRead(data []byte) (*proto.AbyssInfo, error) {
	var rsp proto.AbyssInfoRsp
	if len(data) == 0 {
		return nil, nil
	}
	if err := pb.Unmarshal(data, &rsp); err != nil {
		return nil, err
	}
	if rsp.AbyssInfo == nil {
		return nil, fmt.Errorf("missing abyss info")
	}
	return rsp.AbyssInfo, nil
}
func journeyAbyssPoints(season uint32, history ...*proto.AbyssInfo) journeyAbyssScore {
	score := journeyAbyssScore{best: map[uint32]uint32{}}
	ids, _ := abyssStages(season, 0)
	special, _ := abyssStages(season, 3)
	for _, id := range append(ids, special...) {
		for _, h := range history {
			s := h.GetSeasonInfo()[season]
			if s == nil || s.SeasonId != season {
				continue
			}
			for _, m := range []map[uint32]*proto.AbyssDungeonInfo{s.DungeonInfo, s.DungeonInfo50, s.DungeonInfo0} {
				row := m[id]
				if row == nil || row.DungeonId != id || row.FinishTime < 100 {
					continue
				}
				if best := score.best[id]; best == 0 || best > row.FinishTime {
					score.best[id] = row.FinishTime
				}
			}
		}
	}
	// Scoring is per distinct stage, with milliseconds from the settled run,
	// including when the same stage has been played under different bonuses.
	for id, ms := range score.best {
		cfg := gdconf.GetDungeonConfigure(id)
		if cfg == nil {
			continue
		}
		for _, limit := range []int32{cfg.StarTimer1, cfg.StarTimer2, cfg.StarTimer3} {
			if limit > 0 && uint64(ms) <= uint64(limit)*1000 {
				score.stars++
			}
		}
	}
	return score
}
func (score journeyAbyssScore) count(kind int32, param []int32) uint64 {
	switch kind {
	case 6:
		if len(param) == 0 {
			return 0
		}
		for _, id := range param {
			if id <= 0 || score.best[uint32(id)] == 0 {
				return 0
			}
		}
		return 1
	case 58:
		return score.stars
	case 59:
		return uint64(len(score.best))
	}
	return 0
}
func journeyAbyssProgress(s *model.Player, season uint32) (prior, live journeyAbyssScore, ok bool) {
	h := s.GameplayState()
	original, err := journeyAbyssRead(h.Abyss)
	if err != nil {
		return
	}
	earned, err := journeyAbyssRead(h.LocalAbyss)
	if err != nil {
		return
	}
	prior = journeyAbyssPoints(season, original)
	live = journeyAbyssPoints(season, original, earned)
	ok = true
	return
}
func journeyAbyssReady(s *model.Player, now time.Time) []*proto.Achieve {
	catalog := gdconf.GetProgressionCatalog()
	if catalog == nil || catalog.Abyss == nil || len(s.GameplayState().LocalAbyss) == 0 {
		return nil
	}
	active := gdconf.CurrentAbyssSeason(now)
	var rows []*proto.Achieve
	for _, season := range catalog.Abyss.GetAbyssSeason().GetDatas() {
		id := uint32(season.ID)
		if season.StartTime != "" && active != id {
			continue
		}
		old, live, ok := journeyAbyssProgress(s, id)
		if !ok || len(live.best) == 0 {
			continue
		}
		for _, line := range catalog.Abyss.GetSeasonAchieve().GetDatas() {
			if line.ID != season.SeasonAchieve {
				continue
			}
			for _, goal := range line.SeasonAchieveGroupInfo {
				key := uint32(goal.AchieveID)
				if s.GameplayState().AbyssClaims[fmt.Sprintf("%d:%d", id, key)] {
					continue
				}
				t := gdconf.GetAchieveConfigure(key)
				if t == nil || t.CountParam <= 0 {
					continue
				}
				count := live.count(t.NewAchieveCondition, t.Param)
				if count == 0 || old.count(t.NewAchieveCondition, t.Param) >= uint64(t.CountParam) {
					continue
				}
				rows = append(rows, &proto.Achieve{AchieveId: key, Count: min(count, uint64(t.CountParam))})
			}
		}
	}
	return rows
}
func (g *Game) journeyAbyssNotice(s *model.Player) {
	if rows := journeyAbyssReady(s, time.Now()); len(rows) > 0 {
		g.send(s, 0, &proto.AchieveNotice{Status: 1, Achieves: rows})
	}
}

// The game only accepts progress through AchieveNotice. Once paid, do not
// advertise a goal as payable again. Show the persisted receipts locally.
func journeyAbyssReceipts(s *model.Player, now time.Time) []string {
	catalog := gdconf.GetProgressionCatalog()
	if catalog == nil || catalog.Abyss == nil {
		return nil
	}
	active := gdconf.CurrentAbyssSeason(now)
	var lines []string
	for _, season := range catalog.Abyss.GetAbyssSeason().GetDatas() {
		id := uint32(season.ID)
		if season.StartTime != "" && active != id {
			continue
		}
		old, live, ok := journeyAbyssProgress(s, id)
		if !ok {
			return []string{"当前存档的深渊记录无法读取"}
		}
		if len(live.best) == 0 {
			continue
		}
		ids, _ := abyssStages(id, 0)
		special, _ := abyssStages(id, 3)
		ids = append(ids, special...)
		title := "稳定区"
		if season.StartTime != "" {
			title = fmt.Sprintf("赛季 %d", id)
		}
		lines = append(lines, fmt.Sprintf("%s    ·    %d 星    ·    通关 %d / %d", title, live.stars, len(live.best), len(ids)))
		for _, line := range catalog.Abyss.GetSeasonAchieve().GetDatas() {
			if line.ID != season.SeasonAchieve {
				continue
			}
			for _, goal := range line.SeasonAchieveGroupInfo {
				key := uint32(goal.AchieveID)
				t := gdconf.GetAchieveConfigure(key)
				if t == nil || t.CountParam <= 0 {
					continue
				}
				limit := uint64(t.CountParam)
				if live.count(t.NewAchieveCondition, t.Param) < limit {
					continue
				}
				status := "可领取"
				if s.GameplayState().AbyssClaims[fmt.Sprintf("%d:%d", id, key)] {
					status = "已领取"
				} else if old.count(t.NewAchieveCondition, t.Param) >= limit {
					status = "导入历史"
				}
				label := ""
				switch t.NewAchieveCondition {
				case 6:
					if len(t.Param) != 1 {
						continue
					}
					for index, stage := range ids {
						if stage == uint32(t.Param[0]) {
							label = fmt.Sprintf("第 %d 关    %.2f 秒", index+1, float64(live.best[stage])/1000)
							break
						}
					}
				case 58:
					label = fmt.Sprintf("累计 %d 星", limit)
				case 59:
					label = fmt.Sprintf("累计通关 %d 次", limit)
				}
				if label != "" {
					lines = append(lines, label+"    ·    "+status)
				}
			}
		}
		lines = append(lines, "")
	}
	return lines
}
