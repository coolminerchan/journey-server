package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"sort"
)

type SceneCompletionLedger struct {
	Base       uint32                    `json:"base,omitempty"`
	Categories map[int32]map[uint32]bool `json:"categories,omitempty"`
}

func (s *Player) sourceSceneCount(scene uint32) (uint32, bool) {
	var n uint32
	known := false
	if s.Progress != nil {
		for _, row := range s.Progress.SceneProcesses {
			if row != nil && row.SceneId == scene {
				n = max(n, row.Process)
				known = true
			}
		}
	}
	return n, known
}

// Only a new successful personal event calls this method. The caller excludes
// pre-existing source/local completion. Category limits and explicit ID joins
// are checked here; normal kills and treasure boxes have no mapped category.
func (s *Player) RecordSceneCompletion(scene uint32, kind int32, id uint32, previous bool) bool {
	c := gdconf.GetMapEvents()
	if previous || c == nil || id == 0 || c.CategoryLimits[scene][kind] == 0 {
		return false
	}
	switch kind {
	case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 15:
		if !c.CategoryIDs[scene][kind][id] {
			return false
		}
	default:
		return false
	}
	if s.SceneCompletions == nil {
		s.SceneCompletions = map[uint32]*SceneCompletionLedger{}
	}
	l := s.SceneCompletions[scene]
	if l == nil {
		base, _ := s.sourceSceneCount(scene)
		l = &SceneCompletionLedger{Base: base, Categories: map[int32]map[uint32]bool{}}
		s.SceneCompletions[scene] = l
	}
	if l.Categories == nil {
		l.Categories = map[int32]map[uint32]bool{}
	}
	if l.Categories[kind] == nil {
		l.Categories[kind] = map[uint32]bool{}
	}
	if l.Categories[kind][id] || uint32(len(l.Categories[kind])) >= c.CategoryLimits[scene][kind] {
		return false
	}
	l.Categories[kind][id] = true
	if scene == 1002 && gdconf.GetActivityPolicy().BattlePass == 10010 {
		s.ActivityDirty = true
	}
	return true
}

func (s *Player) SceneCompletedCount(scene uint32) (uint32, bool) {
	total := gdconf.SceneProgressTotal(scene)
	if total == 0 {
		return 0, false
	}
	count, known := s.sourceSceneCount(scene)
	if l := s.SceneCompletions[scene]; l != nil {
		local := uint64(l.Base)
		c := gdconf.GetMapEvents()
		for kind, ids := range l.Categories {
			if c != nil {
				local += uint64(min(uint32(len(ids)), c.CategoryLimits[scene][kind]))
			}
		}
		count = max(count, uint32(min(uint64(total), local)))
		known = true
	}
	return min(count, total), known
}

func (s *Player) SceneProcessView() []*proto.SceneProcess {
	var out []*proto.SceneProcess
	seen := map[uint32]bool{}
	if s.Progress != nil {
		for _, row := range s.Progress.SceneProcesses {
			if row != nil {
				copy := pb.Clone(row).(*proto.SceneProcess)
				if count, known := s.SceneCompletedCount(row.SceneId); known {
					copy.Process = max(copy.Process, count)
				}
				out = append(out, copy)
				seen[row.SceneId] = true
			}
		}
	}
	var ids []uint32
	for scene := range s.SceneCompletions {
		if !seen[scene] {
			ids = append(ids, scene)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, scene := range ids {
		if count, known := s.SceneCompletedCount(scene); known {
			out = append(out, &proto.SceneProcess{SceneId: scene, Process: count})
		}
	}
	return out
}

// SceneProcess is a completed-count numerator. The configured scene-specific
// total supplies its denominator. Missing personal observations stay unknown;
// FullAccess and a display-only fallback are never completion evidence.
func (s *Player) SceneCompletion(scene uint32) (uint32, bool) {
	total := gdconf.SceneProgressTotal(scene)
	if total == 0 {
		return 0, false
	}
	count, known := s.SceneCompletedCount(scene)
	if !known {
		return 0, false
	}
	return uint32(uint64(min(count, total)) * 10000 / uint64(total)), true
}
