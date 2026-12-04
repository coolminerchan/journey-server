package model

import (
	"errors"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
	"math"
	"slices"
	"strings"
	"time"
)

// This data is an explicit, owner-authorized local adjustment, separate from
// captured official protobufs and actual locally timed dungeon completions.
// Personal identifiers belong to private supplement inputs, never defaults.
type ManualAbyssStageClear struct {
	DungeonID             uint32 `json:"dungeon_id"`
	ReferenceFinishTimeMS uint32 `json:"reference_finish_time_ms"`
}

type ManualAbyssPrerequisite struct {
	SeasonID              uint32 `json:"season_id"`
	DungeonID             uint32 `json:"dungeon_id"`
	ReferenceFinishTimeMS uint32 `json:"reference_finish_time_ms"`
}

type ManualAbyssCorrection struct {
	EntryPrerequisite *ManualAbyssPrerequisite `json:"entry_prerequisite,omitempty"`
	Kind              string                   `json:"kind"`
	OwnerUID          uint32                   `json:"owner_uid"`
	SeasonID          uint32                   `json:"season_id"`
	Mode              string                   `json:"mode"`
	StageClears       []ManualAbyssStageClear  `json:"stage_clears"`
	Note              string                   `json:"note"`
}

func (m *ManualAbyssCorrection) ValidateShape(owner uint32) error {
	if m == nil || m.Kind != "user-authorized/manual" || owner == 0 || m.OwnerUID != owner || m.SeasonID == 0 || m.Mode != "ordinary" || len(m.StageClears) == 0 || len(m.StageClears) > 128 || strings.TrimSpace(m.Note) == "" || len(m.Note) > 2048 {
		return errors.New("人工深渊修正的身份、来源或普通通关范围无效")
	}
	seen := map[uint32]bool{}
	for _, row := range m.StageClears {
		if row.DungeonID == 0 || row.ReferenceFinishTimeMS == 0 || seen[row.DungeonID] {
			return errors.New("人工深渊修正包含重复关卡或无效参考用时")
		}
		seen[row.DungeonID] = true
	}
	if e := m.EntryPrerequisite; e != nil && (e.SeasonID == 0 || e.SeasonID == m.SeasonID || e.DungeonID == 0 || e.ReferenceFinishTimeMS == 0 || seen[e.DungeonID]) {
		return errors.New("人工深渊入口前置无效")
	}
	return nil
}

// Validate against the selected instance, both at preview and immediately before
// applying. No old authorization silently transfers to a different season.
func (m *ManualAbyssCorrection) Validate(owner uint32, all *excel.AllAbyssDatas, dungeon func(uint32) *excel.DungeonConfigure, now time.Time) error {
	if e := m.ValidateShape(owner); e != nil {
		return e
	}
	if all == nil || dungeon == nil || gdconf.AbyssSeasonAt(all, now) != m.SeasonID {
		return errors.New("人工深渊修正的目标不是本服当前实际赛季，请重新准备补充档")
	}
	var group, unlock int32
	for _, s := range all.GetAbyssSeason().GetDatas() {
		if uint32(s.ID) == m.SeasonID {
			group = s.SeasonStage
			unlock = s.UnlockDungeonID
		}
	}
	allowed := map[uint32]uint32{}
	for _, g := range all.GetAbyssStage().GetDatas() {
		if g.ID != group {
			continue
		}
		for _, stage := range g.AbyssStageGroupInfo {
			if stage.IsChallengeDungeon || stage.DungeonID <= 0 {
				continue
			}
			id := uint32(stage.DungeonID)
			r := dungeon(id)
			if r == nil || r.StarTimer1 <= 0 || int64(r.StarTimer1)*1000 > math.MaxUint32 || r.FightTime < r.StarTimer1 {
				return errors.New("本服关卡缺少可验证的基础通关参考用时")
			}
			allowed[id] = uint32(r.StarTimer1) * 1000
		}
	}
	if len(allowed) == 0 || len(allowed) != len(m.StageClears) {
		return errors.New("人工深渊修正必须准确对应当前赛季全部普通层，不能含挑战层")
	}
	for _, row := range m.StageClears {
		if allowed[row.DungeonID] != row.ReferenceFinishTimeMS {
			return errors.New("人工深渊关卡或参考用时与本服配置不符")
		}
	}
	if unlock <= 0 {
		if m.EntryPrerequisite != nil {
			return errors.New("本服当前赛季无此人工入口前置")
		}
		return nil
	}
	entry := m.EntryPrerequisite
	if entry == nil || entry.DungeonID != uint32(unlock) {
		return errors.New("人工深渊修正缺少当前赛季实际入口前置")
	}
	var permanentGroup int32
	for _, s := range all.GetAbyssSeason().GetDatas() {
		if uint32(s.ID) == entry.SeasonID && s.StartTime == "" && s.EndTime == "" {
			permanentGroup = s.SeasonStage
		}
	}
	matched := false
	for _, g := range all.GetAbyssStage().GetDatas() {
		if g.ID == permanentGroup {
			for _, r := range g.AbyssStageGroupInfo {
				if r.DungeonID == unlock && !r.IsChallengeDungeon {
					matched = true
				}
			}
		}
	}
	r := dungeon(entry.DungeonID)
	if !matched || r == nil || r.StarTimer1 <= 0 || r.FightTime < r.StarTimer1 || int64(r.StarTimer1)*1000 > math.MaxUint32 || entry.ReferenceFinishTimeMS != uint32(r.StarTimer1)*1000 {
		return errors.New("人工深渊入口前置与永久季基础通关配置不符")
	}
	return nil
}

func (s *Player) MergeManualAbyss(in *ManualAbyssCorrection) {
	if in.ValidateShape(s.PlayerLabel()) != nil {
		return
	}
	h := s.GameplayState()
	if h.ManualAbyss == nil {
		h.ManualAbyss = map[uint32]*ManualAbyssCorrection{}
	}
	out := *in
	out.StageClears = slices.Clone(in.StageClears)
	if in.EntryPrerequisite != nil {
		v := *in.EntryPrerequisite
		out.EntryPrerequisite = &v
	}
	h.ManualAbyss[in.SeasonID] = &out
}

// The reference is displayed in the ordinary progress map, but remains distinct
// from captured history, actual timed clears, teams and ranking submissions.
func (s *Player) appendManualAbyss(out *proto.AbyssInfoRsp) {
	appendClear := func(season, id, finish uint32) {
		row := out.AbyssInfo.SeasonInfo[season]
		if row == nil {
			row = &proto.AbyssSeasonInfo{SeasonId: season}
			out.AbyssInfo.SeasonInfo[season] = row
		}
		if row.DungeonInfo == nil {
			row.DungeonInfo = map[uint32]*proto.AbyssDungeonInfo{}
		}
		if old := row.DungeonInfo[id]; old == nil || old.FinishTime == 0 || old.FinishTime > finish {
			row.DungeonInfo[id] = &proto.AbyssDungeonInfo{DungeonId: id, FinishTime: finish}
		}
	}
	for season, manual := range s.GameplayState().ManualAbyss {
		if manual.ValidateShape(s.PlayerLabel()) != nil || season != manual.SeasonID {
			continue
		}
		for _, clear := range manual.StageClears {
			appendClear(season, clear.DungeonID, clear.ReferenceFinishTimeMS)
		}
		if entry := manual.EntryPrerequisite; entry != nil {
			appendClear(entry.SeasonID, entry.DungeonID, entry.ReferenceFinishTimeMS)
		}
	}
}

// The wire contract is milliseconds (the client divides by 1000).
func abyssDurationMS(started, ended int64) uint32 {
	if ended <= started {
		return 0
	}
	// Unsigned subtraction also avoids signed overflow at the boundary.
	delta := uint64(ended) - uint64(started)
	if delta > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(delta)
}
