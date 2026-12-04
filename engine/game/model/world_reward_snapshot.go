package model

import (
	"bytes"
	"encoding/json"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/protocol/proto"
	"reflect"
	"time"
)

// New static-chest and world temporary-bag operations publish only after their
// complete database snapshot commits. Runtime connections/leases are neither
// serialized as history nor discarded when publishing the successful state.
func (s *Player) WorldRewardSnapshot(change func(*Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode)) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.rewardSnapshot(change, false)
}

func (s *Player) QuestRewardSnapshot(change func(*Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode)) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.rewardSnapshot(change, true)
}

func (s *Player) rewardSnapshot(change func(*Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode), quest bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.rewardSnapshotWithCommit(change, quest, nil)
}

func (s *Player) rewardSnapshotWithCommit(change func(*Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode), quest bool, commit func([]byte, []byte) error) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	before, shadow, status := s.prepareRewardShadow()
	if status != 1 {
		return nil, nil, status
	}
	items, changed, status := change(shadow)
	if status != 1 {
		return nil, nil, status
	}
	if s.VitalityRecovery != nil {
		shadow.CheckpointVitalityClockAt(time.Now())
	}
	after, e := json.Marshal(shadow)
	if e != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	if commit != nil {
		e = commit(before, after)
	} else if !bytes.Equal(before, after) {
		if quest && shadow.GameplayLevel != nil && !reflect.DeepEqual(s.GameplayLevel, shadow.GameplayLevel) {
			e = db.CommitGameplaySnapshot(s.UserId, after, shadow.GameplayLevel.Level, shadow.GameplayLevel.Exp)
		} else {
			e = db.CommitRewardSnapshot(s.UserId, after, nil)
		}
	}
	if e != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	s.publishRewardShadow(shadow)
	return items, changed, 1
}

func (s *Player) prepareRewardShadow() ([]byte, *Player, proto.StatusCode) {
	before, e := json.Marshal(s)
	if e != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	shadow := &Player{UserId: s.UserId, LoginUUID: s.LoginUUID, NickName: s.NickName, Created: s.Created, VitalityLegacyAnchor: s.VitalityLegacyAnchor}
	if json.Unmarshal(before, shadow) != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	if run := shadow.DungeonRun; run != nil {
		if run.Boxes == nil {
			run.Boxes = map[uint32]bool{}
		}
		if run.Coins == nil {
			run.Coins = map[uint32]bool{}
		}
		if run.Kills == nil {
			run.Kills = map[uint32]*DungeonKill{}
		}
		if run.Drops == nil {
			run.Drops = map[uint32]*DungeonDrop{}
		}
	}
	if s.CraftSession != nil {
		copy := *s.CraftSession
		copy.Order = append([]uint32{}, s.CraftSession.Order...)
		copy.Receipts = map[uint32]CraftReceipt{}
		for id, receipt := range s.CraftSession.Receipts {
			if receipt.Response != nil {
				receipt.Response = pb.Clone(receipt.Response).(*proto.HandicraftRsp)
			}
			copy.Receipts[id] = receipt
		}
		shadow.CraftSession = &copy
	}
	if s.Scene != nil && shadow.Scene != nil {
		for id, scene := range s.Scene.SceneMap {
			target := shadow.Scene.SceneMap[id]
			if scene == nil || target == nil {
				continue
			}
			for index, box := range scene.TreasureBoxs {
				dst := target.TreasureBoxs[index]
				if box == nil || dst == nil {
					continue
				}
				dst.PreviewReady = box.PreviewReady
				dst.PreviewSession = box.PreviewSession
				if box.PickupReceipts != nil {
					dst.PickupReceipts = map[uint32]*TreasurePickupReceipt{}
					for pid, r := range box.PickupReceipts {
						if r == nil {
							continue
						}
						v := &TreasurePickupReceipt{Pick: r.Pick}
						for _, item := range r.Items {
							v.Items = append(v.Items, pb.Clone(item).(*proto.ItemDetail))
						}
						dst.PickupReceipts[pid] = v
					}
				}
			}
		}
	}
	if s.Dungeon != nil && shadow.Dungeon != nil {
		copyBoxes := func(src, dst *DungeonInfo) {
			if src == nil || dst == nil {
				return
			}
			for id, old := range src.TreasureBoxes {
				if next := dst.TreasureBoxes[id]; old != nil && next != nil {
					next.PreviewReady, next.PreviewSession = old.PreviewReady, old.PreviewSession
					if old.PickupReceipts != nil {
						next.PickupReceipts = map[uint32]*TreasurePickupReceipt{}
						for packet, receipt := range old.PickupReceipts {
							if receipt == nil {
								continue
							}
							copy := &TreasurePickupReceipt{Pick: receipt.Pick}
							for _, item := range receipt.Items {
								copy.Items = append(copy.Items, pb.Clone(item).(*proto.ItemDetail))
							}
							next.PickupReceipts[packet] = copy
						}
					}
				}
			}
		}
		for scene, infos := range s.Dungeon.SceneDungeons {
			for id, info := range infos {
				copyBoxes(info, shadow.Dungeon.SceneDungeons[scene][id])
			}
		}
		for id, info := range s.Dungeon.DungeonMap {
			copyBoxes(info, shadow.Dungeon.DungeonMap[id])
		}
	}
	shadow.HydrateNebulaObserved()
	return before, shadow, 1
}

func (s *Player) publishRewardShadow(shadow *Player) {
	// Preserve live box identity for existing scene/UI references, after commit.
	if s.Scene != nil && shadow.Scene != nil {
		for id, scene := range shadow.Scene.SceneMap {
			old := s.Scene.SceneMap[id]
			if scene == nil || old == nil {
				continue
			}
			for index, box := range scene.TreasureBoxs {
				if live := old.TreasureBoxs[index]; live != nil && box != nil {
					*live = *box
					scene.TreasureBoxs[index] = live
				}
			}
		}
	}
	if s.Dungeon != nil && shadow.Dungeon != nil {
		seen := map[*DungeonInfo]bool{}
		publishInfo := func(old, next *DungeonInfo) *DungeonInfo {
			if old == nil || next == nil {
				return next
			}
			if seen[old] {
				return old
			}
			seen[old] = true
			next.RunStartedAt = old.RunStartedAt
			next.RunEnded = old.RunEnded
			for key, box := range next.TreasureBoxes {
				if live := old.TreasureBoxes[key]; live != nil && box != nil {
					*live = *box
					next.TreasureBoxes[key] = live
				}
			}
			*old = *next
			return old
		}
		for scene, rows := range shadow.Dungeon.SceneDungeons {
			for id, info := range rows {
				rows[id] = publishInfo(s.Dungeon.SceneDungeons[scene][id], info)
			}
		}
		for id, info := range shadow.Dungeon.DungeonMap {
			shadow.Dungeon.DungeonMap[id] = publishInfo(s.Dungeon.DungeonMap[id], info)
		}
	}
	if old, next := s.DungeonRun, shadow.DungeonRun; old != nil && next != nil && old.ID == next.ID && old.Entered == next.Entered {
		next.ZeroMonsterSession = old.ZeroMonsterSession
		if next.Boxes == nil {
			next.Boxes = map[uint32]bool{}
		}
		if next.Coins == nil {
			next.Coins = map[uint32]bool{}
		}
		if next.Kills == nil {
			next.Kills = map[uint32]*DungeonKill{}
		}
		if next.Drops == nil {
			next.Drops = map[uint32]*DungeonDrop{}
		}
		for id, drop := range next.Drops {
			if live := old.Drops[id]; live != nil && drop != nil {
				*live = *drop
				next.Drops[id] = live
			}
		}
		*old = *next
		shadow.DungeonRun = old
	}
	publishActivityPlayer(s, shadow)
	s.CraftSession = shadow.CraftSession
}
