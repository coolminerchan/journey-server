package saveimport

import (
	"fmt"
	"sort"

	pb "google.golang.org/protobuf/proto"
	wire "gucooing/lolo/protocol/proto"
)

// A shared channel's owner is not necessarily the captured account. Without
// per-field owner IDs, its historical flags/states must not become personal
// progress. Keep the original archive, and admit only consistent owner context.
func (a *Archive) ownsWorldHistory(scene *wire.SceneData) bool {
	return a.PlayerID != 0 && a.UID != 0 && scene.ChannelId == a.PlayerID && scene.ChannelLabel == a.UID
}

type sceneHistoryOwnership struct {
	flags      map[[3]uint32]bool
	scenic     map[[2]uint32]bool
	challenges map[uint32]bool
	riddles    map[uint32]bool
	sources    map[string]bool
}

func (h *sceneHistoryOwnership) forImport(a *Archive, record SceneRecord) *wire.SceneData {
	scene := record.Scene
	if a.ownsWorldHistory(scene) {
		return scene
	}
	if h.sources == nil {
		h.flags = map[[3]uint32]bool{}
		h.scenic = map[[2]uint32]bool{}
		h.challenges = map[uint32]bool{}
		h.riddles = map[uint32]bool{}
		h.sources = map[string]bool{}
	}
	for _, row := range scene.Flags {
		if row.GetBattleId() != 0 {
			h.flags[[3]uint32{scene.SceneId, uint32(row.Type), row.BattleId}] = true
			if row.Type == 1 {
				h.scenic[[2]uint32{scene.SceneId, row.BattleId}] = true
			}
		}
	}
	for _, row := range scene.Challenges {
		if row.GetChallengeId() != 0 {
			h.challenges[row.ChallengeId] = true
		}
	}
	for _, row := range scene.Riddles {
		if row.GetRiddleId() != 0 {
			h.riddles[row.RiddleId] = true
		}
	}
	if len(scene.Flags)+len(scene.Challenges)+len(scene.Riddles) > 0 {
		h.sources[record.Source] = true
	}
	// Strip both the active scene snapshot and merge inputs. Merely skipping
	// MergeChallenge/MergeRiddle would leak these states back through Captured.
	copy := pb.Clone(scene).(*wire.SceneData)
	copy.Flags, copy.Challenges, copy.Riddles = nil, nil, nil
	return copy
}

func (h *sceneHistoryOwnership) report(p *Plan) {
	if len(h.sources) == 0 {
		return
	}
	p.Counts["unattributed_scene_flags"] = len(h.flags)
	p.Counts["unattributed_scenic_points"] = len(h.scenic)
	p.Counts["unattributed_timed_challenges"] = len(h.challenges)
	p.Counts["unattributed_world_riddles"] = len(h.riddles)
	for source := range h.sources {
		p.Sources["world/unattributed_scene_history"] = append(p.Sources["world/unattributed_scene_history"], source)
	}
	sort.Strings(p.Sources["world/unattributed_scene_history"])
	p.Warnings = append(p.Warnings, fmt.Sprintf("共享或归属不明的场景历史本次未恢复：景点 %d 项、限时挑战 %d 项、世界挑战 %d 项（场景标记共 %d 项）。未知不代表未完成；原始记录保留在账号 ZIP 中，明确属于本人的挑战用时仍单独恢复。", len(h.scenic), len(h.challenges), len(h.riddles), len(h.flags)))
}
