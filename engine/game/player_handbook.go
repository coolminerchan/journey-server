package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"maps"
	"slices"
)

type handbookPoint struct{ scene, dungeon, reward uint32 }

func handbookEntry(id uint32) (handbookPoint, bool) {
	flag := gdconf.GetFlagConfigure(id)
	if flag == nil || flag.SceneID <= 0 {
		return handbookPoint{}, false
	}
	entry := handbookPoint{scene: uint32(flag.SceneID)}
	if item := gdconf.GetManualItemByFlagId(id); item != nil {
		entry.reward = uint32(item.UnLockRewardID)
	} else if item := gdconf.GetManualDungeonItemByFlagId(id); item != nil {
		entry.reward = uint32(item.UnLockRewardID)
		if parts := flag.FlagGroupInfo; len(parts) > 0 && parts[0].GetRelationID() > 0 {
			entry.dungeon = uint32(parts[0].RelationID)
		}
	} else {
		return handbookPoint{}, false
	}
	return entry, true
}

func handbookRow(s *model.Player, id uint32, entry handbookPoint) *proto.ManualFlag {
	status, found := s.Handbook[id]
	row := &proto.ManualFlag{FlagId: id, Status: status}
	if entry.dungeon != 0 {
		info := s.Dungeon.LookupDungeonInScene(entry.scene, entry.dungeon)
		if info != nil {
			rows, _ := dungeonHistoryTasks(s, entry.scene, entry.dungeon)
			for _, objective := range rows {
				rule := gdconf.GetAchieveConfigure(objective.AchieveId)
				if rule != nil && rule.CountParam > 0 && objective.Count >= uint64(rule.CountParam) {
					row.DungeonTaskFinishNum++
				}
			}
			found = found || info.EnterTimes > 0 || info.FinishTimes > 0 || info.LastEnterTime > 0 || info.LastFinishTime > 0 || info.AllTaskFinished || row.DungeonTaskFinishNum > 0
		}
	}
	if !found {
		return nil
	}
	return row
}

func (g *Game) ManualList(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.ManualListRsp{Status: proto.StatusCode_StatusCode_Ok}
	ids := map[uint32]bool{}
	for id := range gdconf.GetManualItemMap() {
		ids[id] = true
	}
	for id := range gdconf.GetManualDungeonItemMap() {
		ids[id] = true
	}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		entry, ok := handbookEntry(id)
		if ok {
			if row := handbookRow(s, id, entry); row != nil {
				rsp.Flags = append(rsp.Flags, row)
			}
		}
	}
	g.send(s, msg.PacketId, rsp)
}

func (g *Game) ManualFlagUnlock(s *model.Player, msg *alg.GameMsg) {
	id := msg.Body.(*proto.ManualFlagUnlockReq).FlagId
	rsp := &proto.ManualFlagUnlockRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	defer g.send(s, msg.PacketId, rsp)
	entry, ok := handbookEntry(id)
	if !ok {
		return
	}
	if row := handbookRow(s, id, entry); row != nil {
		rsp.Status = 1
		rsp.Flag = row
		return
	}
	if g.worldHistoryScene(s) != entry.scene {
		rsp.Status = proto.StatusCode_StatusCode_ManualNotUnlock
		return
	}
	_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if p.Handbook == nil {
			p.Handbook = make(map[uint32]proto.RewardStatus)
		}
		p.Handbook[id] = proto.RewardStatus_RewardStatus_NotReward
		return nil, nil, 1
	})
	if rsp.Status == 1 {
		rsp.Flag = handbookRow(s, id, entry)
	}
}

func (g *Game) ManualFlagReward(s *model.Player, msg *alg.GameMsg) {
	id := msg.Body.(*proto.ManualFlagRewardReq).FlagId
	rsp := &proto.ManualFlagRewardRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	defer g.send(s, msg.PacketId, rsp)
	entry, ok := handbookEntry(id)
	if !ok {
		return
	}
	rsp.Flag = handbookRow(s, id, entry)
	if rsp.Flag == nil {
		rsp.Status = proto.StatusCode_StatusCode_ManualNotUnlock
		return
	}
	if rsp.Flag.Status == proto.RewardStatus_RewardStatus_Reward {
		rsp.Status = proto.StatusCode_StatusCode_ManualRewarded
		return
	}
	rewards, ok := questRewardPool(entry.reward, progressLevel(s))
	if !ok || len(rewards) == 0 {
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return p.ActivityTransaction(nil, rewards, func(next *model.Player) proto.StatusCode {
			if next.Handbook == nil {
				next.Handbook = make(map[uint32]proto.RewardStatus)
			}
			next.Handbook[id] = proto.RewardStatus_RewardStatus_Reward
			return 1
		})
	})
	if rsp.Status == 1 {
		rsp.Flag = handbookRow(s, id, entry)
		g.PackNoticeByItems(s, changed)
	}
}
