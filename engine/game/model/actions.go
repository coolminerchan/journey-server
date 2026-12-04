package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"sort"
)

type OfflineExtras struct {
	Actions []uint32 `json:"actions,omitempty"`
}

// Character animations use a different protocol from chat emojis. A zero
// study timestamp is the completed-study value observed in real captures.
func (s *Player) ActionUnlockNotice() *proto.AchieveActionUnLockNotice {
	rsp := &proto.AchieveActionUnLockNotice{Status: 1, StudyAction: map[uint32]int64{}}
	if s.Progress != nil && s.Progress.Actions != nil {
		rsp = pb.Clone(s.Progress.Actions).(*proto.AchieveActionUnLockNotice)
	}
	if rsp.StudyAction == nil {
		rsp.StudyAction = map[uint32]int64{}
	}
	known := map[uint32]bool{}
	for _, id := range rsp.ActionIdLst {
		known[id] = true
	}
	if cfg := gdconf.GetLifeUtilityConfig(); cfg != nil {
		for id := range cfg.BasicActions {
			if gdconf.DefaultActionAllowed(id) {
				known[id] = true
			}
		}
		if s.OfflineExtras != nil {
			for _, id := range s.OfflineExtras.Actions {
				study, supported := cfg.Actions[id]
				if !supported || !gdconf.DefaultActionAllowed(id) {
					continue
				}
				known[id] = true
				if study {
					if _, exists := rsp.StudyAction[id]; !exists {
						rsp.StudyAction[id] = 0
					}
				}
			}
		}
		// Local server policy opens the complete client-listable directory for
		// every account. This is a read projection, not captured unlock history.
		for id, study := range cfg.Actions {
			if !gdconf.DefaultActionAllowed(id) {
				continue
			}
			known[id] = true
			if study {
				if _, exists := rsp.StudyAction[id]; !exists {
					rsp.StudyAction[id] = 0
				}
			}
		}
	}
	rsp.ActionIdLst = nil
	for id := range known {
		rsp.ActionIdLst = append(rsp.ActionIdLst, id)
	}
	sort.Slice(rsp.ActionIdLst, func(i, j int) bool { return rsp.ActionIdLst[i] < rsp.ActionIdLst[j] })
	return rsp
}
