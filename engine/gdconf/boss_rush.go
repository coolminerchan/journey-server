package gdconf

import (
	"fmt"
	"sort"
	"time"
)

type BossStage struct {
	DungeonID, BeginDay uint32
	MaxHP               uint64
}
type BossGoal struct{ AchieveID, RewardID uint32 }
type BossSeason struct {
	ID, SeasonStage, SeasonAchieve, BattleCostItem, BattleTime uint32
	StartTime, EndTime, ShowRankTime                           string
	Start, End, RankAt                                         int64
	Stages                                                     []BossStage
	Goals                                                      []BossGoal
}

func loadBossSeasons(dir string) (map[uint32]*BossSeason, error) {
	seasons, err := readActivityRows[BossSeason](dir, "BossRush", "BossRushSeason")
	if err != nil {
		return nil, err
	}
	stages, err := readActivityRows[struct {
		ID                     uint32
		BossRushStageGroupInfo []BossStage
	}](dir, "BossRush", "BossRushStage")
	if err != nil {
		return nil, err
	}
	goals, err := readActivityRows[struct {
		ID                       uint32
		BossRushAchieveGroupInfo []BossGoal
	}](dir, "BossRush", "BossRushAchieve")
	if err != nil {
		return nil, err
	}
	out := map[uint32]*BossSeason{}
	zone := time.FixedZone("CST", 8*3600)
	for _, season := range seasons {
		a, e := time.ParseInLocation(time.DateTime, season.StartTime, zone)
		b, e2 := time.ParseInLocation(time.DateTime, season.EndTime, zone)
		rank, e3 := time.ParseInLocation(time.DateTime, season.ShowRankTime, zone)
		if e != nil || e2 != nil || e3 != nil || !b.After(a) || season.ID == 0 || season.BattleTime == 0 || out[season.ID] != nil {
			return nil, fmt.Errorf("invalid Boss Rush season %d", season.ID)
		}
		season.Start, season.End, season.RankAt = a.Unix(), b.Unix(), rank.Unix()
		for _, row := range stages {
			if row.ID == season.SeasonStage {
				season.Stages = row.BossRushStageGroupInfo
				break
			}
		}
		for _, row := range goals {
			if row.ID == season.SeasonAchieve {
				season.Goals = row.BossRushAchieveGroupInfo
				break
			}
		}
		if len(season.Stages) == 0 || len(season.Goals) == 0 {
			return nil, fmt.Errorf("missing Boss Rush stages or goals %d", season.ID)
		}
		for _, row := range season.Stages {
			if row.MaxHP == 0 || row.DungeonID == 0 || row.BeginDay == 0 {
				return nil, fmt.Errorf("invalid Boss Rush stage %d", season.ID)
			}
		}
		out[season.ID] = &season
	}
	return out, nil
}

// Explicitly reopened editions retain their original receipts. The new
// window starts at the owner's policy timestamp and has the original duration.
func (c *ActivityCatalog) BossWindow(request uint32, now int64, policy *ActivityPolicy) (*BossSeason, bool) {
	if c == nil {
		return nil, false
	}
	override := uint32(0)
	if policy != nil {
		override = policy.BossRushSeasonOverride
	}
	if request == 0 {
		request = override
	}
	if request == 0 {
		var ids []int
		for id := range c.BossSeasons {
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		for _, id := range ids {
			r := c.BossSeasons[uint32(id)]
			if r.Start <= now && now < r.End {
				return r, true
			}
		}
		return nil, false
	}
	orig := c.BossSeasons[request]
	if orig == nil {
		return nil, false
	}
	r := *orig
	if override == r.ID && policy.ChangedAt > 0 && (policy.ChangedAt < r.Start || policy.ChangedAt >= r.End) {
		delta := policy.ChangedAt - r.Start
		r.Start += delta
		r.End += delta
		r.RankAt += delta
	}
	return &r, (override == 0 || override == request) && r.Start <= now && now < r.End
}
