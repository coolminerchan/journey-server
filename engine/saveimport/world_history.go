package saveimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	wire "gucooing/lolo/protocol/proto"
)

func (p *Plan) importWorldRecord(record Record) {
	s := p.Player
	used := true
	switch m := record.Message.(type) {
	case *wire.WorldLevelAchieveListRsp:
		s.MergeWorldLevelSnapshot(m)
	case *wire.AbilityBadgeListRsp:
		s.MergeNebula(m)
	case *wire.AbilityBadgePageBoxActiveRsp:
		if m.Status == 1 && m.Page != 0 && m.BoxId != 0 {
			s.MergeNebula(&wire.AbilityBadgeListRsp{Status: 1, AbilityBadgePages: []*wire.AbilityBadgePageInfo{{Page: m.Page, ActiveBoxIds: []uint32{m.BoxId}}}})
		}
	case *wire.AbilityBadgePageRewardRsp:
		if m.Status == 1 && m.Page != 0 {
			s.MergeNebula(&wire.AbilityBadgeListRsp{Status: 1, AbilityBadgePages: []*wire.AbilityBadgePageInfo{{Page: m.Page, IsReward: true}}})
		}
	case *wire.AbilityBadgeAchieveRewardRsp:
		if m.Status == 1 {
			s.MergeNebula(&wire.AbilityBadgeListRsp{Status: 1, AbilityBadgeRewardAchieveIds: m.AchieveIds})
		}
	case *wire.ChallengeStateUpdateRsp:
		if m.Status == 1 {
			s.MergeChallenge(m.ChallengeData)
		}
	case *wire.RiddleStateUpdateRsp:
		if m.Status == 1 {
			s.MergeRiddle(m.RiddleData)
		}
	case *wire.GetCollectItemIdsRsp:
		if m.Status == 1 {
			s.RecordCollectedIDs(m.ItemIds...)
		}
	case *wire.CollectMoonRsp:
		if m.Status == 1 {
			s.RecordMoonID(m.MoonId)
		}
	case *wire.ChallengeFriendRankRsp:
		if m.Status != 1 || m.SelfChallenge == nil || m.SelfChallenge.PlayerId != p.PlayerID {
			used = false
			break
		}
		for _, v := range m.SelfChallenge.ChallengeInfos {
			s.MergeSelfChallenge(v)
		}
	case *wire.GetCollectMoonInfoRsp:
		if m.Status == 1 {
			for _, id := range m.CollectedMoonIds {
				s.RecordMoonID(id)
			}
		}
	default:
		used = false
	}
	if used {
		h := s.WorldHistory()
		if h.Sources == nil {
			h.Sources = map[string]string{}
		}
		raw, _ := pb.MarshalOptions{Deterministic: true}.Marshal(record.Message)
		hash := sha256.Sum256(raw)
		h.Sources[p.SHA256+":"+record.Source] = hex.EncodeToString(hash[:])
		p.Sources[fmt.Sprintf("world/%s", record.Message.ProtoReflect().Descriptor().Name())] = append(p.Sources[fmt.Sprintf("world/%s", record.Message.ProtoReflect().Descriptor().Name())], record.Source)
	}
}
func (p *Plan) worldCounts() {
	h := p.Player.WorldHistory()
	if h.WorldLevelManual != nil {
		p.Counts["world_level_manual_corrections"] = 1
		p.Counts["world_level_manual_unlocks"] = len(h.WorldLevelManual.Unlocked)
		p.Counts["world_level_manual_conditions"] = len(h.WorldLevelManual.Achieves)
	}
	if h.WorldLevel != nil {
		p.Counts["world_level_snapshots"] = 1
		p.Counts["world_level_achievements"] = len(h.WorldLevel.Achieves)
		p.Counts["world_level_unlocks"] = len(h.WorldLevel.UnlockWorldLevels)
	}
	n := h.Nebula
	if n != nil {
		p.Counts["nebula_pages"] = len(n.AbilityBadgePages)
		for _, page := range n.AbilityBadgePages {
			p.Counts["nebula_active_nodes"] += len(page.ActiveBoxIds)
		}
		p.Counts["nebula_achievements"] = len(n.AbilityBadgeAchieves)
		p.Counts["nebula_rewarded_achievements"] = len(n.AbilityBadgeRewardAchieveIds)
	}
	p.Counts["global_collected_ids"] = len(h.CollectedIDs)
	p.Counts["timed_challenges"] = len(h.Challenges)
	p.Counts["world_riddles"] = len(h.Riddles)
	p.Counts["self_challenge_times"] = len(h.SelfChallenge)
	known := map[uint32]bool{}
	for _, row := range p.Player.Progress.Moons {
		for _, id := range row.CollectedMoonIds {
			known[id] = true
		}
	}
	for _, id := range h.MoonIDs {
		if !known[id] {
			p.Counts["unmapped_moon_ids"]++
		}
	}
	for _, scene := range p.Player.Scene.SceneMap {
		if scene.Captured != nil {
			p.Counts["scenic_and_battle_flags"] += len(scene.Captured.Flags)
			for _, f := range scene.Captured.Flags {
				if f.GetType() == 1 && (f.GetFinishTimes() > 0 || f.GetState() == wire.BattleState_BattleState_Finish) {
					p.Counts["completed_scenic_points"]++
				}
			}
		}
	}
}

// Supplement recovery deliberately excludes balances, equipment, levels, life
// progression, active runs, activity seasons and all home layouts.
func mergeWorldOnly(current *model.Player, incoming *model.Player) {
	current.MergeWorldHistory(incoming)
}
