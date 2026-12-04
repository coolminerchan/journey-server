package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

// The client has a preview for the Torii's fourth upgrade. Other devices
// have no configured upgrade bundle.
func deviceRewards(scene, area, level uint32) []gdconf.ActivityReward {
	if scene == 1 && area == 1006 && level == 4 {
		return []gdconf.ActivityReward{{ItemID: 102, ItemNum: 10}, {ItemID: 192, ItemNum: 10}, {ItemID: 1, ItemNum: 300}}
	}
	return nil
}

func deviceData(scene uint32, a *model.AreaData) *proto.AreaData {
	row := a.AreaData()
	for _, r := range deviceRewards(scene, a.AreaId, a.Level) {
		row.Items = append(row.Items, &proto.BaseItem{ItemId: r.ItemID, Num: r.ItemNum})
	}
	return row
}

var areaCategories = [9]int32{0, 6, 1, 7, 8, 9, 5, 14, 15}

func deviceObjectives(s *model.Player, scene, area, level uint32) ([]*proto.Achieve, bool) {
	catalog := gdconf.GetMapEvents()
	if catalog == nil || !catalog.Areas[scene][area] {
		return nil, false
	}
	device := catalog.Devices[area]
	if device == nil {
		return nil, false
	}
	goals, ok := device.Tiers[level]
	if !ok {
		return nil, false
	}
	local := s.GetSceneModel().GetSceneInfo(scene)
	counts := map[int32]map[uint32]bool{}
	record := func(kind int32, point uint32) {
		if device.Points[kind][point] {
			if counts[kind] == nil {
				counts[kind] = map[uint32]bool{}
			}
			counts[kind][point] = true
		}
	}
	for i, category := range areaCategories {
		if ledger := s.SceneCompletions[scene]; ledger != nil {
			for id, done := range ledger.Categories[category] {
				if done {
					record(int32(i)+11, id)
				}
			}
		}
	}
	for kind, collection := range local.Collections {
		if kind >= 1 && kind <= 6 && collection != nil {
			for id, item := range collection.ItemMap {
				if item != nil {
					record(int32(kind)+11, id)
				}
			}
		}
	}
	if local.Captured != nil {
		for _, c := range local.Captured.Collections {
			if c != nil && c.Type >= 1 && c.Type <= 6 {
				for id, item := range c.ItemMap {
					if item != nil {
						record(int32(c.Type)+11, id)
					}
				}
			}
		}
	}
	flags, challenges, riddles := s.WorldSnapshot(scene)
	for _, f := range flags {
		if f.Type == proto.EMissionType_EMissionType_ScenicSpot && (f.State == 1 || f.FinishTimes > 0) {
			record(11, f.BattleId)
		}
	}
	for _, c := range challenges {
		if c.State == 1 && c.UseTime > 0 {
			// A challenge result may be present in every scene snapshot. A shared
			// point needs the local completion ledger to disambiguate it.
			if world := gdconf.GetPreservedWorld(); world != nil {
				if spec, ok := world.Challenges[c.ChallengeId]; ok && spec.SceneID == scene {
					record(18, c.ChallengeId)
				}
			}
		}
	}
	for _, r := range riddles {
		if r.State == 1 && r.IsWin && len(catalog.RiddleScenes[r.RiddleId]) == 1 && catalog.RiddleScenes[r.RiddleId][scene] {
			record(19, r.RiddleId)
		}
	}
	rows := make([]*proto.Achieve, 0, len(goals))
	complete := true
	for _, id := range goals {
		rule := gdconf.GetAchieveConfigure(id)
		if rule == nil || rule.NewAchieveCondition < 11 || rule.NewAchieveCondition > 19 || rule.CountParam <= 0 {
			return nil, false
		}
		goal := uint64(rule.CountParam)
		amount := min(uint64(len(counts[rule.NewAchieveCondition])), goal)
		rows = append(rows, &proto.Achieve{AchieveId: id, Count: amount})
		if amount < goal {
			complete = false
		}
	}
	return rows, complete
}

func (g *Game) AreaAchieveList(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.AreaAchieveListReq)
	rsp := &proto.AreaAchieveListRsp{Status: proto.StatusCode_StatusCode_BadReq, AreaId: req.AreaId}
	defer g.send(s, msg.PacketId, rsp)
	scene := g.worldHistoryScene(s)
	c := gdconf.GetMapEvents()
	if c == nil || !c.Areas[scene][req.AreaId] || c.Devices[req.AreaId] == nil {
		return
	}
	level := uint32(1)
	if a := s.GetSceneModel().GetSceneInfo(scene).AreaRecord(req.AreaId); a != nil {
		level = max(level, a.Level)
	}
	rsp.Achieves, _ = deviceObjectives(s, scene, req.AreaId, level)
	rsp.Status = 1
}

func (g *Game) AreaLevelUp(s *model.Player, msg *alg.GameMsg) {
	id := msg.Body.(*proto.AreaLevelUpReq).AreaId
	rsp := &proto.AreaLevelUpRsp{Status: proto.StatusCode_StatusCode_BadReq}
	if msg.PacketId != 0 {
		if g.mpReplay(s, msg, rsp) {
			return
		}
		defer g.mpActionReply(s, msg, rsp)
	} else {
		defer g.send(s, msg.PacketId, rsp)
	}
	scene := g.worldHistoryScene(s)
	c := gdconf.GetMapEvents()
	if c == nil || !c.Areas[scene][id] || c.Devices[id] == nil {
		return
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		a := p.GetSceneModel().GetSceneInfo(scene).AreaRecord(id)
		if a == nil || a.AreaState != 1 {
			return nil, nil, proto.StatusCode_StatusCode_AreaNotUnlock
		}
		level := max(uint32(1), a.Level)
		if _, exists := c.Devices[id].Tiers[level+1]; !exists {
			return nil, nil, proto.StatusCode_StatusCode_AreaLevelLimit
		}
		if rows, done := deviceObjectives(p, scene, id, level); len(rows) == 0 || !done {
			return nil, nil, proto.StatusCode_StatusCode_AreaLevelQuestNotFinish
		}
		return p.ActivityTransaction(nil, deviceRewards(scene, id, level), func(next *model.Player) proto.StatusCode {
			updated := *a
			updated.Level = level + 1
			next.GetSceneModel().GetSceneInfo(scene).GetAreaDatas()[id] = &updated
			next.RecordActivityEvent(140, 0, 1)
			return 1
		})
	})
	if a := s.GetSceneModel().GetSceneInfo(scene).AreaRecord(id); a != nil {
		rsp.Area = deviceData(scene, a)
		rsp.Achieves, _ = deviceObjectives(s, scene, id, max(uint32(1), a.Level))
	}
	if len(changed) > 0 {
		g.PackNoticeByItems(s, changed)
	}
}
