package model

import (
	"crypto/sha256"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"slices"
	"sort"
	"time"
)

// Immutable protobuf snapshots are stored as bytes, never JSON oneof objects.
// Local positive events and claims are separate from the original evidence.
type CapturedGachaPage struct {
	Source string `json:"source"`
	Raw    []byte `json:"raw"`
}
type GameplayProgress struct {
	DailyTaskArchive []byte                            `json:"dailyTaskArchive,omitempty"`
	ManualAbyss      map[uint32]*ManualAbyssCorrection `json:"manualAbyss,omitempty"`
	Completed        map[uint32]int64                  `json:"completed,omitempty"`
	AbyssTeams       map[uint32][]*proto.Team          `json:"abyssTeams,omitempty"`
	AbyssTeamIndex   uint32                            `json:"abyssTeamIndex,omitempty"`
	LocalAbyss       []byte                            `json:"localAbyss,omitempty"`
	AbyssClaims      map[string]bool                   `json:"abyssClaims,omitempty"`
	AbyssBonus       proto.AbyssRankType               `json:"abyssBonus,omitempty"`
	Abyss            []byte                            `json:"abyss,omitempty"`
	Groups           map[uint32][]byte                 `json:"groups,omitempty"`
	RewardedGroups   []uint32                          `json:"rewardedGroups,omitempty"`
	Counts           map[uint32]uint64                 `json:"counts,omitempty"`
	Claims           []uint32                          `json:"claims,omitempty"`
	PosterStates     map[uint32]proto.RewardStatus     `json:"posterStates,omitempty"`
	GachaList        []byte                            `json:"gachaList,omitempty"`
	GachaRecords     []CapturedGachaPage               `json:"gachaRecords,omitempty"`
	Sources          map[string]string                 `json:"sources,omitempty"`
}

func (s *Player) GameplayState() *GameplayProgress {
	if s.GameplayProgress == nil {
		s.GameplayProgress = &GameplayProgress{}
	}
	return s.GameplayProgress
}

func (s *Player) ImportGameplayMessage(message pb.Message, sourcePlayerID uint32, sources ...string) bool {
	switch message.(type) {
	case *proto.AbyssInfoRsp, *proto.GetAchieveOneGroupRsp, *proto.GetAchieveGroupListRsp, *proto.PosterIllustrationListRsp, *proto.GachaListRsp, *proto.GachaRecordRsp:
	default:
		return false
	}
	h := s.GameplayState()
	switch m := message.(type) {
	case *proto.AbyssInfoRsp:
		if m.Status != 1 || m.AbyssInfo == nil || (m.AbyssInfo.PlayerId != 0 && m.AbyssInfo.PlayerId != sourcePlayerID) {
			return false
		}
		incoming, _ := pb.Marshal(m)
		h.Abyss = mergeAbyssEvidence(h.Abyss, incoming)
	case *proto.GetAchieveOneGroupRsp:
		if m.Status != 1 || m.CurrentGroupAchieveInfo.GetGroupId() == 0 {
			return false
		}
		if h.Groups == nil {
			h.Groups = map[uint32][]byte{}
		}
		id := m.CurrentGroupAchieveInfo.GroupId
		h.Groups[id] = mergeAchievementSnapshot(h.Groups[id], m)
		if m.IsReward {
			h.RewardedGroups = unionIDs(h.RewardedGroups, []uint32{id})
		}
	case *proto.GetAchieveGroupListRsp:
		if m.Status != 1 {
			return false
		}
		h.RewardedGroups = unionIDs(h.RewardedGroups, m.RewardedGroupIdLst)
	case *proto.PosterIllustrationListRsp:
		if m.Status != 1 {
			return false
		}
		if h.PosterStates == nil {
			h.PosterStates = map[uint32]proto.RewardStatus{}
		}
		for _, row := range m.PosterIllustrations {
			if row != nil && row.PosterIllustrationId > 0 {
				h.PosterStates[row.PosterIllustrationId] = row.Status
			}
		}
	case *proto.GachaListRsp:
		if m.Status != 1 {
			return false
		}
		incoming, _ := pb.Marshal(m)
		h.GachaList = mergeGachaEvidence(h.GachaList, incoming)
	case *proto.GachaRecordRsp:
		if m.Status != 1 {
			return false
		}
		raw, _ := pb.Marshal(m)
		key := fmt.Sprintf("%x", sha256.Sum256(raw))
		if len(sources) > 0 {
			key = sources[0]
		}
		h.GachaRecords = append(h.GachaRecords, CapturedGachaPage{Source: key, Raw: raw})
	default:
		return false
	}
	return true
}

func (s *Player) AchievementGroup(id uint32) *proto.OneGroupAchieveInfo {
	h := s.GameplayState()
	out := &proto.OneGroupAchieveInfo{GroupId: id}
	var raw proto.GetAchieveOneGroupRsp
	if pb.Unmarshal(h.Groups[id], &raw) == nil && raw.CurrentGroupAchieveInfo != nil {
		out = pb.Clone(raw.CurrentGroupAchieveInfo).(*proto.OneGroupAchieveInfo)
	}
	counts := map[uint32]uint64{}
	for _, a := range out.AchieveLst {
		counts[a.AchieveId] = a.Count
	}
	if c := gdconf.GetProgressionCatalog(); c != nil {
		for _, task := range c.Tasks[id] {
			aid := uint32(task.AchieveConditionID)
			counts[aid] = max(counts[aid], h.Counts[aid])
		}
	}
	finished := map[uint32]bool{}
	for _, v := range out.FinishAchieveLst {
		finished[v.AchieveId] = true
	}
	for aid, stamp := range h.Completed {
		if c := gdconf.GetProgressionCatalog(); c != nil && c.TaskGroups[aid] == id && !finished[aid] {
			out.FinishAchieveLst = append(out.FinishAchieveLst, &proto.FinishAchieveInfo{AchieveId: aid, FinishTime: stamp})
		}
	}
	out.AchieveLst = nil
	for aid, count := range counts {
		out.AchieveLst = append(out.AchieveLst, &proto.Achieve{AchieveId: aid, Count: count})
	}
	sort.Slice(out.AchieveLst, func(i, j int) bool { return out.AchieveLst[i].AchieveId < out.AchieveLst[j].AchieveId })
	for _, aid := range h.Claims {
		if c := gdconf.GetProgressionCatalog(); c != nil && c.TaskGroups[aid] == id {
			out.RewardedAchieveIdLst = unionIDs(out.RewardedAchieveIdLst, []uint32{aid})
		}
	}
	return out
}

func (s *Player) AchievementCount(id uint32) uint64 {
	if c := gdconf.GetProgressionCatalog(); c != nil {
		for _, a := range s.AchievementGroup(c.TaskGroups[id]).AchieveLst {
			if a.AchieveId == id {
				return a.Count
			}
		}
	}
	return 0
}

func (s *Player) RecordGlobalAchievementEvent(condition int32, param uint32, amount uint64) {
	c := gdconf.GetProgressionCatalog()
	if c == nil || amount == 0 {
		return
	}
	h := s.GameplayState()
	for aid := range c.TaskGroups {
		r := gdconf.GetAchieveConfigure(aid)
		if r == nil || r.CountParam <= 0 || r.NewAchieveCondition != condition {
			continue
		}
		if len(r.Param) > 0 && !slices.Contains(r.Param, int32(param)) {
			continue
		}
		old := s.AchievementCount(aid)
		if h.Counts == nil {
			h.Counts = map[uint32]uint64{}
		}
		if old > math.MaxUint64-amount {
			old = math.MaxUint64
		} else {
			old += amount
		}
		next := min(old, uint64(r.CountParam))
		h.Counts[aid] = next
		if s.AchievementDirty == nil {
			s.AchievementDirty = map[uint32]bool{}
		}
		s.AchievementDirty[aid] = true
		if next >= uint64(r.CountParam) && h.Completed[aid] == 0 {
			if h.Completed == nil {
				h.Completed = map[uint32]int64{}
			}
			h.Completed[aid] = time.Now().Unix()
		}
	}
}

// A source snapshot may only add observed progress and claim evidence. Current
// local counters and receipts are never replaced by an earlier recording.
func mergeAchievementSnapshot(previous []byte, incoming *proto.GetAchieveOneGroupRsp) []byte {
	out := pb.Clone(incoming).(*proto.GetAchieveOneGroupRsp)
	var old proto.GetAchieveOneGroupRsp
	if pb.Unmarshal(previous, &old) == nil && old.CurrentGroupAchieveInfo != nil {
		a, b := old.CurrentGroupAchieveInfo, out.CurrentGroupAchieveInfo
		seen := map[uint32]*proto.Achieve{}
		for _, v := range b.AchieveLst {
			if v != nil {
				seen[v.AchieveId] = v
			}
		}
		for _, v := range a.AchieveLst {
			if v == nil {
				continue
			}
			if cur := seen[v.AchieveId]; cur != nil {
				cur.Count = max(cur.Count, v.Count)
			} else {
				b.AchieveLst = append(b.AchieveLst, pb.Clone(v).(*proto.Achieve))
			}
		}
		b.RewardedAchieveIdLst = unionIDs(b.RewardedAchieveIdLst, a.RewardedAchieveIdLst)
		done := map[uint32]*proto.FinishAchieveInfo{}
		for _, v := range b.FinishAchieveLst {
			done[v.AchieveId] = v
		}
		for _, v := range a.FinishAchieveLst {
			if prior := done[v.AchieveId]; prior == nil {
				b.FinishAchieveLst = append(b.FinishAchieveLst, pb.Clone(v).(*proto.FinishAchieveInfo))
			} else if v.FinishTime > 0 && (prior.FinishTime == 0 || v.FinishTime < prior.FinishTime) {
				prior.FinishTime = v.FinishTime
			}
		}
		out.IsReward = out.IsReward || old.IsReward
	}
	sort.Slice(out.CurrentGroupAchieveInfo.AchieveLst, func(i, j int) bool {
		return out.CurrentGroupAchieveInfo.AchieveLst[i].AchieveId < out.CurrentGroupAchieveInfo.AchieveLst[j].AchieveId
	})
	out.CurrentGroupAchieveInfo.RewardedAchieveIdLst = unionIDs(nil, out.CurrentGroupAchieveInfo.RewardedAchieveIdLst)
	sort.Slice(out.CurrentGroupAchieveInfo.FinishAchieveLst, func(i, j int) bool {
		return out.CurrentGroupAchieveInfo.FinishAchieveLst[i].AchieveId < out.CurrentGroupAchieveInfo.FinishAchieveLst[j].AchieveId
	})
	raw, _ := (pb.MarshalOptions{Deterministic: true}).Marshal(out)
	return raw
}
func (s *Player) MergeGameplayProgress(source *Player) {
	if source == nil || source.GameplayProgress == nil {
		return
	}
	h, src := s.GameplayState(), source.GameplayProgress
	// Undated source evidence is not a current-day claim/credit ledger. Keep an
	// already retained snapshot rather than guessing which capture is newer.
	if len(h.DailyTaskArchive) == 0 {
		h.DailyTaskArchive = append([]byte(nil), src.DailyTaskArchive...)
	}
	for _, correction := range src.ManualAbyss {
		s.MergeManualAbyss(correction)
	}
	if len(h.LocalAbyss) == 0 {
		h.LocalAbyss = append([]byte(nil), src.LocalAbyss...)
	}
	if h.AbyssClaims == nil {
		h.AbyssClaims = map[string]bool{}
	}
	for key, claimed := range src.AbyssClaims {
		if claimed {
			h.AbyssClaims[key] = true
		}
	}
	h.Abyss = mergeAbyssEvidence(h.Abyss, src.Abyss)
	if h.Groups == nil {
		h.Groups = map[uint32][]byte{}
	}
	for id, raw := range src.Groups {
		var m proto.GetAchieveOneGroupRsp
		if pb.Unmarshal(raw, &m) == nil && m.CurrentGroupAchieveInfo != nil {
			h.Groups[id] = mergeAchievementSnapshot(h.Groups[id], &m)
		}
	}
	h.RewardedGroups = unionIDs(h.RewardedGroups, src.RewardedGroups)
	if h.Counts == nil {
		h.Counts = map[uint32]uint64{}
	}
	for id, n := range src.Counts {
		h.Counts[id] = max(h.Counts[id], n)
	}
	h.Claims = unionIDs(h.Claims, src.Claims)
	if h.Completed == nil {
		h.Completed = map[uint32]int64{}
	}
	for id, stamp := range src.Completed {
		if h.Completed[id] == 0 {
			h.Completed[id] = stamp
		}
	}
	if h.PosterStates == nil {
		h.PosterStates = map[uint32]proto.RewardStatus{}
	}
	for id, state := range src.PosterStates {
		if prior, ok := h.PosterStates[id]; !ok || state > prior {
			h.PosterStates[id] = state
		}
	}
	h.GachaList = mergeGachaEvidence(h.GachaList, src.GachaList)
	known := map[string]bool{}
	for _, page := range h.GachaRecords {
		known[page.Source] = true
	}
	for _, page := range src.GachaRecords {
		if !known[page.Source] {
			h.GachaRecords = append(h.GachaRecords, CapturedGachaPage{Source: page.Source, Raw: append([]byte(nil), page.Raw...)})
			known[page.Source] = true
		}
	}

	if h.Sources == nil {
		h.Sources = map[string]string{}
	}
	for key, digest := range src.Sources {
		h.Sources[key] = digest
	}
	s.HydrateGameplayGacha()
}

func (s *Player) RecordPosterUnlock(id uint32) {
	cfg := gdconf.GetPosterAllInfo(id)
	if cfg == nil || cfg.PosterIllustration == nil || !cfg.PosterIllustration.IsShow {
		return
	}
	h := s.GameplayState()
	if h.PosterStates == nil {
		h.PosterStates = map[uint32]proto.RewardStatus{}
	}
	key := uint32(cfg.PosterInfo.IllustrationID)
	if _, known := h.PosterStates[key]; !known {
		h.PosterStates[key] = proto.RewardStatus_RewardStatus_NotReward
	}
}
