package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
)

type BossSeasonRecord struct {
	Info       *proto.BossRushInfo                `json:"info"`
	Best       map[int32]*proto.BossRushStageInfo `json:"best,omitempty"`
	Claims     map[uint32]bool                    `json:"claims,omitempty"`
	Phase      string                             `json:"phase,omitempty"`
	StartedMS  int64                              `json:"startedMs,omitempty"`
	Checkpoint *proto.BossRushStageBattleInfo     `json:"checkpoint,omitempty"`
	LastDigest string                             `json:"lastDigest,omitempty"`
	LastResult *proto.BossRushLeaveStageRsp       `json:"lastResult,omitempty"`
}

func NewBossSeason(r *gdconf.BossSeason) *BossSeasonRecord {
	info := &proto.BossRushInfo{SeasonId: r.ID, CurrentStageIndex: -1, StartTime: r.Start * 1000, EndTime: r.End * 1000, ShowRankTime: r.RankAt * 1000}
	for i := range r.Stages {
		info.StageInfos = append(info.StageInfos, &proto.BossRushStageInfo{StageIndex: int32(i)})
	}
	return &BossSeasonRecord{Info: info}
}
func (s *Player) BossSeason(r *gdconf.BossSeason) *BossSeasonRecord {
	if s.BossRush == nil {
		s.BossRush = map[uint32]*BossSeasonRecord{}
	}
	v := s.BossRush[r.ID]
	if v == nil || v.Info == nil {
		v = NewBossSeason(r)
		s.BossRush[r.ID] = v
	}
	v.Info.StartTime, v.Info.EndTime, v.Info.ShowRankTime = r.Start*1000, r.End*1000, r.RankAt*1000
	return v
}
func (v *BossSeasonRecord) Finish() {
	i := v.Info
	if v.Best == nil {
		v.Best = map[int32]*proto.BossRushStageInfo{}
	}
	var sum uint64
	for _, stage := range i.StageInfos {
		if stage == nil {
			continue
		}
		if stage.TotalScore > stage.BestScore {
			stage.BestScore = stage.TotalScore
			v.Best[stage.StageIndex] = pb.Clone(stage).(*proto.BossRushStageInfo)
		}
		sum += stage.BestScore
		stage.TotalScore, stage.TotalDamageHp, stage.TotalConsumeTime = 0, 0, 0
		stage.Teams = nil
	}
	i.BestTotalScore = max(i.BestTotalScore, sum)
	i.CurrentStageIndex = -1
	i.ChallengeEndTime = 0
	i.UsedCharacters = nil
	v.Phase = "idle"
	v.Checkpoint = nil
	v.StartedMS = 0
}
func (v *BossSeasonRecord) Detail() *proto.BossRushSeasonDetail {
	i := v.Info
	r := &proto.BossRushSeasonDetail{SeasonId: i.SeasonId, Score: i.BestTotalScore, RankRatio: i.TotalRankRatio}
	for _, stage := range i.StageInfos {
		if stage == nil {
			continue
		}
		row := &proto.BossRushSeasonDetailStage{StageIndex: stage.StageIndex, BestScore: stage.BestScore, IsPassed: stage.IsPassed}
		if best := v.Best[stage.StageIndex]; best != nil {
			row.Teams = slices.Clone(best.Teams)
		}
		r.Stage = append(r.Stage, row)
	}
	return r
}
