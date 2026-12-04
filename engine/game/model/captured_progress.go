package model

import (
	"gucooing/lolo/protocol/proto"
	"sync/atomic"
)

var fullAccess atomic.Bool

func SetFullAccess(enabled bool) { fullAccess.Store(enabled) }
func FullAccess() bool           { return fullAccess.Load() }
func (s *Player) CanEnterScene(sceneID uint32) bool {
	if FullAccess() || sceneID == 9999 {
		return true
	}
	return s.Progress != nil && s.Scene != nil && s.Scene.SceneMap[sceneID] != nil
}
func (s *Player) CanEnterDungeon(sceneID, dungeonID uint32) bool {
	if FullAccess() {
		return true
	}
	if s.Progress == nil {
		return false
	}
	return s.Dungeon != nil && s.Dungeon.SceneDungeons[sceneID] != nil && s.Dungeon.SceneDungeons[sceneID][dungeonID] != nil
}

// CapturedProgress seeds the account state from an import. Normal gameplay
// updates life progress; entrance policy alone never rewrites saved history.
// The source archive is retained separately as immutable import evidence.
type CapturedProgress struct {
	World           *WorldHistory                                         `json:"worldHistory,omitempty"`
	SourceUID       uint32                                                `json:"sourceUid"`
	SourcePlayerID  uint32                                                `json:"sourcePlayerId"`
	UnlockFunctions []uint32                                              `json:"unlockFunctions"`
	Quest           *proto.QuestDetail                                    `json:"quest,omitempty"`
	SceneProcesses  []*proto.SceneProcess                                 `json:"sceneProcesses"`
	Moons           map[uint32]*proto.GetCollectMoonInfoRsp               `json:"moons,omitempty"`
	Life            map[uint32]*proto.GetLifeInfoRsp                      `json:"life,omitempty"`
	LifeHistory     map[uint32]*proto.GetOneTypeLifePictorialBookCountRsp `json:"lifeHistory,omitempty"`
	Actions         *proto.AchieveActionUnLockNotice                      `json:"actions,omitempty"`
	Contacts        map[uint32]*proto.FriendBriefInfo                     `json:"contacts,omitempty"`
	SocialLists     map[uint32]*proto.FriendRsp                           `json:"socialLists,omitempty"`
	SocialOverrides map[uint32]proto.FriendStatus                         `json:"socialOverrides,omitempty"`
}

// PlayerLabel is the visible account UID. UserId remains the local relational
// key used by rooms, friends and inventory ownership.
func (s *Player) PlayerLabel() uint32 {
	if s.Progress != nil && s.Progress.SourceUID != 0 {
		return s.Progress.SourceUID
	}
	return s.UserId
}
