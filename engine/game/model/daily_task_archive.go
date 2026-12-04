package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/proto"
)

// Preserve the separate four-slot random-task domain from Main field37. These
// source fields have no date and no completion-progress field. They do not
// authorize a new DailyTaskExchange or enter the per-map Side schedule.
func (s *Player) ImportDailyTaskArchive(task *proto.PlayerDailyTask) bool {
	if task == nil || len(task.Tasks) == 0 || len(task.Tasks) > 64 {
		return false
	}
	for slot, id := range task.Tasks {
		if slot == 0 || slot > 64 || id == 0 {
			return false
		}
	}
	raw, err := pb.Marshal(task)
	if err != nil {
		return false
	}
	s.GameplayState().DailyTaskArchive = raw
	return true
}

func (s *Player) DailyTaskArchiveView() *proto.PlayerDailyTask {
	if s.GameplayProgress != nil && len(s.GameplayProgress.DailyTaskArchive) != 0 {
		row := &proto.PlayerDailyTask{}
		if pb.Unmarshal(s.GameplayProgress.DailyTaskArchive, row) == nil {
			return row
		}
	}
	// Keep the existing safe empty shape for accounts with no observed field37.
	// No progress value, completion, or spendable new-day credit is fabricated.
	return &proto.PlayerDailyTask{Tasks: map[uint32]uint32{}}
}
