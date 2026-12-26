package model

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/proto"
	"slices"
	"sort"
)

// Durable, account-owned history is independent of channel objects and daily
// collection respawns. An empty snapshot never revokes an observed claim.
type WorldHistory struct {
	WorldLevelManual *WorldLevelCorrection                 `json:"worldLevelManual,omitempty"`
	WorldLevel       *proto.WorldLevelAchieveListRsp       `json:"worldLevel,omitempty"`
	Nebula           *proto.AbilityBadgeListRsp            `json:"nebula,omitempty"`
	CollectedIDs     []uint32                              `json:"collectedIds,omitempty"`
	Challenges       map[uint32]*proto.ChallengeData       `json:"challenges,omitempty"`
	Riddles          map[uint32]*proto.RiddleData          `json:"riddles,omitempty"`
	SelfChallenge    map[uint32]*proto.PlayerChallengeInfo `json:"selfChallenge,omitempty"`
	MoonIDs          []uint32                              `json:"moonIds,omitempty"`
	Sources          map[string]string                     `json:"sources,omitempty"`
}

func (s *Player) WorldTransition(key string, state proto.BattleState) bool {
	s.worldRunMu.Lock()
	defer s.worldRunMu.Unlock()
	if _, ok := proto.BattleState_name[int32(state)]; !ok {
		return false
	}
	if s.WorldRuns == nil {
		s.WorldRuns = map[string]bool{}
	}
	if state == proto.BattleState_BattleState_Start {
		if len(s.WorldRuns) > 256 {
			clear(s.WorldRuns)
		}
		s.WorldRuns[key] = true
		return true
	}
	if !s.WorldRuns[key] {
		return false
	}
	delete(s.WorldRuns, key)
	return true
}

func (s *Player) WorldRunActive(key string) bool {
	s.worldRunMu.RLock()
	defer s.worldRunMu.RUnlock()
	return s.WorldRuns[key]
}

func (s *Player) CancelWorldRuns() {
	s.worldRunMu.Lock()
	defer s.worldRunMu.Unlock()
	s.WorldRuns = nil
}
func (s *Player) WorldHistory() *WorldHistory {
	if s.Progress == nil {
		s.Progress = &CapturedProgress{}
	}
	if s.Progress.World == nil {
		s.Progress.World = &WorldHistory{}
	}
	return s.Progress.World
}
func unionIDs(a, b []uint32) []uint32 {
	out := make([]uint32, 0, len(a)+len(b))
	seen := make(map[uint32]bool, len(a)+len(b))
	for _, list := range [][]uint32{a, b} {
		for _, id := range list {
			if id != 0 && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	slices.Sort(out)
	return out
}
func (s *Player) NebulaState() *proto.AbilityBadgeListRsp {
	h := s.WorldHistory()
	if h.Nebula == nil {
		h.Nebula = &proto.AbilityBadgeListRsp{Status: 1}
	}
	return h.Nebula
}
func (s *Player) NebulaPage(page uint32) *proto.AbilityBadgePageInfo {
	n := s.NebulaState()
	for _, p := range n.AbilityBadgePages {
		if p.GetPage() == page {
			return p
		}
	}
	p := &proto.AbilityBadgePageInfo{Page: page}
	n.AbilityBadgePages = append(n.AbilityBadgePages, p)
	return p
}
func (s *Player) MergeNebula(in *proto.AbilityBadgeListRsp) {
	if in == nil || in.Status != 1 {
		return
	}
	n := s.NebulaState()
	for _, p := range in.AbilityBadgePages {
		if p == nil || p.Page == 0 {
			continue
		}
		v := s.NebulaPage(p.Page)
		v.ActiveBoxIds = unionIDs(v.ActiveBoxIds, p.ActiveBoxIds)
		v.IsReward = v.IsReward || p.IsReward
	}
	for _, a := range in.AbilityBadgeAchieves {
		if a == nil || a.AchieveId == 0 {
			continue
		}
		var found *proto.Achieve
		for _, x := range n.AbilityBadgeAchieves {
			if x.GetAchieveId() == a.AchieveId {
				found = x
				break
			}
		}
		if found == nil {
			n.AbilityBadgeAchieves = append(n.AbilityBadgeAchieves, pb.Clone(a).(*proto.Achieve))
		} else {
			found.Count = max(found.Count, a.Count)
		}
	}
	n.AbilityBadgeRewardAchieveIds = unionIDs(n.AbilityBadgeRewardAchieveIds, in.AbilityBadgeRewardAchieveIds)
	sort.Slice(n.AbilityBadgePages, func(i, j int) bool { return n.AbilityBadgePages[i].Page < n.AbilityBadgePages[j].Page })
	sort.Slice(n.AbilityBadgeAchieves, func(i, j int) bool { return n.AbilityBadgeAchieves[i].AchieveId < n.AbilityBadgeAchieves[j].AchieveId })
}
func (s *Player) RecordCollectedIDs(ids ...uint32) {
	h := s.WorldHistory()
	h.CollectedIDs = unionIDs(h.CollectedIDs, ids)
}
func (s *Player) CollectedItemIDs() []uint32 {
	out := append([]uint32{}, s.WorldHistory().CollectedIDs...)
	for _, scene := range s.GetSceneModel().GetSceneMap() {
		for _, collection := range scene.GetCollections() {
			for id, row := range collection.ItemMap {
				if row != nil && row.ItemId != 0 {
					out = append(out, row.ItemId)
				} else {
					out = append(out, id)
				}
			}
		}
	}
	return unionIDs(nil, out)
}
func (s *Player) RecordMoonID(id uint32) {
	h := s.WorldHistory()
	h.MoonIDs = unionIDs(h.MoonIDs, []uint32{id})
}
func (s *Player) MergeMoonSnapshot(in *proto.GetCollectMoonInfoRsp) {
	if in == nil || in.Status != 1 || in.SceneId == 0 {
		return
	}
	s.WorldHistory()
	if s.Progress.Moons == nil {
		s.Progress.Moons = map[uint32]*proto.GetCollectMoonInfoRsp{}
	}
	out := pb.Clone(in).(*proto.GetCollectMoonInfoRsp)
	if old := s.Progress.Moons[in.SceneId]; old != nil {
		out.CollectedMoonIds = unionIDs(out.CollectedMoonIds, old.CollectedMoonIds)
		for _, m := range old.EmotionMoons {
			found := false
			for _, row := range out.EmotionMoons {
				if row.GetMoonId() == m.GetMoonId() {
					row.Interacted = row.Interacted || m.Interacted
					found = true
				}
			}
			if !found {
				out.EmotionMoons = append(out.EmotionMoons, pb.Clone(m).(*proto.EmotionMoonInfo))
			}
		}
	}
	s.Progress.Moons[in.SceneId] = out
	for _, id := range out.CollectedMoonIds {
		s.RecordMoonID(id)
	}
	collection := s.GetSceneModel().GetSceneInfo(in.SceneId).GetCollectionInfo(proto.ECollectionType_ECollectionType_CollectMoonPiece)
	collection.CollectedMoonIds = unionIDs(collection.CollectedMoonIds, out.CollectedMoonIds)
	collection.PreserveMoonHistory = true
}
func (s *Player) MergeChallenge(in *proto.ChallengeData) {
	if in == nil || in.ChallengeId == 0 {
		return
	}
	h := s.WorldHistory()
	if h.Challenges == nil {
		h.Challenges = map[uint32]*proto.ChallengeData{}
	}
	old := h.Challenges[in.ChallengeId]
	v := pb.Clone(in).(*proto.ChallengeData)
	if old != nil {
		v.Star = max(v.Star, old.Star)
		if old.UseTime > 0 && (v.UseTime == 0 || v.UseTime > old.UseTime) {
			v.UseTime = old.UseTime
		}
		if old.State == proto.BattleState_BattleState_Finish {
			v.State = old.State
		}
	}
	h.Challenges[in.ChallengeId] = v
}
func (s *Player) MergeRiddle(in *proto.RiddleData) {
	if in == nil || in.RiddleId == 0 {
		return
	}
	h := s.WorldHistory()
	if h.Riddles == nil {
		h.Riddles = map[uint32]*proto.RiddleData{}
	}
	v := pb.Clone(in).(*proto.RiddleData)
	if old := h.Riddles[in.RiddleId]; old != nil {
		v.IsWin = v.IsWin || old.IsWin
		if old.State == proto.BattleState_BattleState_Finish {
			v.State = old.State
		}
	}
	h.Riddles[in.RiddleId] = v
}
func (s *Player) MergeSelfChallenge(in *proto.PlayerChallengeInfo) {
	if in == nil || in.ChallengeId == 0 {
		return
	}
	h := s.WorldHistory()
	if h.SelfChallenge == nil {
		h.SelfChallenge = map[uint32]*proto.PlayerChallengeInfo{}
	}
	if old := h.SelfChallenge[in.ChallengeId]; old == nil || old.UseTime == 0 || (in.UseTime > 0 && in.UseTime < old.UseTime) {
		h.SelfChallenge[in.ChallengeId] = pb.Clone(in).(*proto.PlayerChallengeInfo)
	}
}
func (s *Player) MergeFlag(sceneID uint32, in *proto.FlagBattleData) {
	if in == nil || in.BattleId == 0 {
		return
	}
	scene := s.GetSceneModel().GetSceneInfo(sceneID)
	if scene.Captured == nil {
		scene.Captured = &proto.SceneData{SceneId: sceneID}
	}
	for i, old := range scene.Captured.Flags {
		if old.GetBattleId() == in.BattleId && old.GetType() == in.Type {
			v := pb.Clone(in).(*proto.FlagBattleData)
			v.FinishTimes = max(v.FinishTimes, old.FinishTimes)
			if old.State == proto.BattleState_BattleState_Finish {
				v.State = old.State
			}
			scene.Captured.Flags[i] = v
			return
		}
	}
	scene.Captured.Flags = append(scene.Captured.Flags, pb.Clone(in).(*proto.FlagBattleData))
}
func (s *Player) MergeWorldHistory(other *Player) {
	if other == nil || other.Progress == nil {
		return
	}
	h := other.Progress.World
	for _, moon := range other.Progress.Moons {
		s.MergeMoonSnapshot(moon)
	}
	if h != nil {
		s.MergeWorldLevelSnapshot(h.WorldLevel)
		s.MergeWorldLevelCorrection(h.WorldLevelManual)
		s.MergeNebula(h.Nebula)
		s.RecordCollectedIDs(h.CollectedIDs...)
		for _, v := range h.Challenges {
			s.MergeChallenge(v)
		}
		for _, v := range h.Riddles {
			s.MergeRiddle(v)
		}
		for _, v := range h.SelfChallenge {
			s.MergeSelfChallenge(v)
		}
		for _, id := range h.MoonIDs {
			s.RecordMoonID(id)
		}
		out := s.WorldHistory()
		if out.Sources == nil {
			out.Sources = map[string]string{}
		}
		for k, v := range h.Sources {
			out.Sources[k] = v
		}
	}
	if other.Scene != nil {
		for id, info := range other.Scene.SceneMap {
			if info.Captured != nil {
				for _, v := range info.Captured.Challenges {
					s.MergeChallenge(v)
				}
				for _, v := range info.Captured.Riddles {
					s.MergeRiddle(v)
				}
				for _, f := range info.Captured.Flags {
					s.MergeFlag(id, f)
				}
			}
		}
	}
}
func (s *Player) WorldSnapshot(sceneID uint32) ([]*proto.FlagBattleData, []*proto.ChallengeData, []*proto.RiddleData) {
	flags := []*proto.FlagBattleData{}
	challenges := map[uint32]*proto.ChallengeData{}
	riddles := map[uint32]*proto.RiddleData{}
	if in := s.GetSceneModel().GetSceneInfo(sceneID).Captured; in != nil {
		for _, v := range in.Flags {
			if v != nil {
				flags = append(flags, pb.Clone(v).(*proto.FlagBattleData))
			}
		}
		for _, v := range in.Challenges {
			if v != nil {
				challenges[v.ChallengeId] = pb.Clone(v).(*proto.ChallengeData)
			}
		}
		for _, v := range in.Riddles {
			if v != nil {
				riddles[v.RiddleId] = pb.Clone(v).(*proto.RiddleData)
			}
		}
	}
	// The official scene protocol carries global challenge/riddle histories.
	// Keep them global rather than guessing ownership from the containing scene.
	h := s.WorldHistory()
	for id, v := range h.Challenges {
		challenges[id] = pb.Clone(v).(*proto.ChallengeData)
	}
	for id, v := range h.Riddles {
		riddles[id] = pb.Clone(v).(*proto.RiddleData)
	}
	cs := []*proto.ChallengeData{}
	rs := []*proto.RiddleData{}
	for _, v := range challenges {
		cs = append(cs, v)
	}
	for _, v := range riddles {
		rs = append(rs, v)
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].ChallengeId < cs[j].ChallengeId })
	sort.Slice(rs, func(i, j int) bool { return rs[i].RiddleId < rs[j].RiddleId })
	return flags, cs, rs
}

// A scene refresh during a retry must not replace an active Start with an old
// durable success. These are cloned wire rows; historical bests and claims are
// untouched. World runs end when the player leaves the scene/channel or logs in.
func (s *Player) CurrentWorldSnapshot(sceneID uint32) ([]*proto.FlagBattleData, []*proto.ChallengeData, []*proto.RiddleData) {
	flags, challenges, riddles := s.WorldSnapshot(sceneID)
	// A stored Start without a live run cannot be finished after
	// reconnect. Let the client offer a new attempt, without deleting
	// personal history or accepting an unstarted completion request.
	if sceneID == 1 {
		flags = slices.DeleteFunc(flags, func(row *proto.FlagBattleData) bool {
			if row.State != proto.BattleState_BattleState_Start || row.FinishTimes != 0 {
				return false
			}
			var quest uint32
			switch {
			case row.Type == 0 && row.BattleId == 110310:
				quest = 101074
			case row.Type == 1 && row.BattleId == 1002:
				quest = 100074
			default:
				return false
			}
			return s.QuestRecord(quest).GetStatus() == 1 &&
				!s.WorldRunActive(fmt.Sprintf("flag/%d/%d/%d", sceneID, row.Type, row.BattleId))
		})
	}
	for _, row := range flags {
		if s.WorldRunActive(fmt.Sprintf("flag/%d/%d/%d", sceneID, row.Type, row.BattleId)) {
			row.State = proto.BattleState_BattleState_Start
		}
	}
	for _, row := range challenges {
		if s.WorldRunActive(fmt.Sprintf("challenge/%d", row.ChallengeId)) {
			row.State = proto.BattleState_BattleState_Start
			row.UseTime = 0
		}
	}
	for _, row := range riddles {
		if s.WorldRunActive(fmt.Sprintf("riddle/%d/%d", sceneID, row.RiddleId)) {
			row.State = proto.BattleState_BattleState_Start
			row.IsWin = false
		}
	}
	return flags, challenges, riddles
}
