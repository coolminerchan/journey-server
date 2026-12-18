package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
	"slices"
	"time"
)

func (g *Game) DungeonView(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonViewReq)
	rsp := &proto.DungeonViewRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	defer g.send(s, msg.PacketId, rsp)
	cfg := gdconf.GetDungeonConfigure(req.DungeonId)
	if cfg == nil {
		return
	}
	parent := uint32(0)
	if s.DungeonRun != nil {
		parent = s.DungeonRun.Parent
	}
	if scene := g.getWordInfo().getScenePlayer(s); scene != nil && scene.CurScene != nil {
		if _, inside := scene.CurScene.(*model.SceneDungeon); !inside {
			parent = scene.CurScene.GetSceneId()
		}
	}
	info := s.GetDungeonModel().GetDungeonInScene(parent, req.DungeonId)
	rsp.Status = 1
	rsp.DungeonData = info.DungeonData()
	rsp.TaskDataLst, _ = dungeonHistoryTasks(s, parent, req.DungeonId)
}
func (g *Game) DungeonEnter(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonEnterReq)
	if cached, done := s.LifeActionReplay(msg.PacketId, req); done {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, &proto.DungeonEnterRsp{Status: proto.StatusCode_StatusCode_BadReq})
		}
		return
	}
	rsp := g.enterDungeon(s, req, false)
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) enterDungeon(s *model.Player, req *proto.DungeonEnterReq, repeat bool) *proto.DungeonEnterRsp {
	rsp := &proto.DungeonEnterRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.CurScene == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return rsp
	}
	parent := sp.CurScene.GetSceneId()
	_, inside := sp.CurScene.(*model.SceneDungeon)
	if inside {
		if !repeat || s.DungeonRun == nil || sp.LastScene == nil || s.DungeonRun.Started > 0 && s.DungeonRun.Ended == 0 && !s.DungeonRun.Failed {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			return rsp
		}
		parent = s.DungeonRun.Parent
	} else if repeat {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInDungeon
		return rsp
	}
	cfg := gdconf.GetDungeonConfigure(req.DungeonId)
	scene := gdconf.GetDungeonSceneInfo(req.DungeonId)
	if cfg == nil || scene == nil || len(scene.Info.GetBorn()) == 0 {
		return rsp
	}
	key := resourceDungeonKey(req.DungeonId)
	if (key != 0 && (repeat || s.PendingResourceKey != key)) || (key == 0 && !s.CanEnterDungeon(parent, req.DungeonId)) {
		rsp.Status = proto.StatusCode_StatusCode_DungeonUnlock
		return rsp
	}
	basic, ok := db.GetGameBasic(s.UserId)
	if !ok || s.CurrentLevel(basic.Level) < uint32(cfg.NeedPlayerLevel) {
		rsp.Status = proto.StatusCode_StatusCode_PlayerLevelLimit
		return rsp
	}
	if req.CostItemId != 0 && req.CostItemId != uint32(cfg.ItemID) && req.CostItemId != key {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return rsp
	}
	seen := map[uint32]bool{}
	team := []uint32{req.Char1, req.Char2, req.Char3}
	n := 0
	for _, id := range team {
		if id == 0 {
			continue
		}
		if seen[id] || s.GetCharacterModel().GetCharacterMap()[id] == nil {
			rsp.Status = proto.StatusCode_StatusCode_DungeonTeamError
			return rsp
		}
		seen[id] = true
		n++
	}
	if n == 0 || n > int(cfg.UseCharacterMaxNumber) {
		rsp.Status = proto.StatusCode_StatusCode_DungeonTeamError
		return rsp
	}
	// Before replacing an older run, retain only its already accepted objective
	// facts. A failed checkpoint leaves the current run and scene untouched.
	if old := s.DungeonRun; old != nil && gdconf.GetDungeonConfigure(old.ID) != nil {
		if s.GetDungeonModel().GetDungeonInScene(old.Parent, old.ID).ObjectiveCounts == nil {
			_, _, code := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
				checkpointDungeonObjectives(p)
				return nil, nil, 1
			})
			if code != 1 {
				rsp.Status = code
				return rsp
			}
		}
	}
	info := s.GetDungeonModel().EnsureDungeonInScene(parent, req.DungeonId)
	if key == 0 && !cfg.CanRePlay && info.FinishTimes > 0 && !model.FullAccess() {
		rsp.Status = proto.StatusCode_StatusCode_DungeonCantReward
		return rsp
	}
	teamInfo := model.TeamInfo{Char1: req.Char1, Char2: req.Char2, Char3: req.Char3}
	begin := func(p *model.Player) {
		row := p.GetDungeonModel().EnsureDungeonInScene(parent, req.DungeonId)
		row.Pos, row.Rot, row.TeamInfo = req.Pos, req.Rot, teamInfo
		row.RunStartedAt, row.RunEnded, row.TreasureBoxes = 0, false, nil
		p.EnterDungeonRun(req.DungeonId, parent, time.Now())
		p.DungeonRun.FeePaid = cfg.NewConsumptionMode == 1 || key != 0
	}
	var entryChanges []*proto.ItemDetail
	if key != 0 {
		_, entryChanges, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			return p.LifeTransaction(map[uint32]int64{key: 1}, nil, func() { p.PendingResourceKey = 0; begin(p) })
		})
		if rsp.Status != 1 {
			return rsp
		}
	} else {
		if cfg.NewConsumptionMode == 1 {
			costs, err := dungeonFee(cfg)
			if err != nil {
				return rsp
			}
			_, entryChanges, rsp.Status = s.GameplayTransaction(costs, nil, nil, func() {})
			if rsp.Status != 1 {
				return rsp
			}
		}
		begin(s)
	}
	info = s.GetDungeonModel().EnsureDungeonInScene(parent, req.DungeonId)
	info.RunStartedAt, info.RunEnded = 0, false
	boxes := info.GetTreasureBoxes()
	pos, rot := gdconf.GetSceneInfoRandomBorn(scene.Info.GetBorn())
	newScene := &model.SceneDungeon{ScenePlayerInfo: model.NewScenePlayerInfo(s, new(uint32), &info.TeamInfo, gdconf.ConfigVector3ToProtoVector3(pos), gdconf.ConfigVector4ToProtoVector3(rot)), Info: info}
	s.CancelFishing()
	if held := s.JourneyStowTools(req.Char1, req.Char2, req.Char3); len(held) != 0 {
		g.PackNoticeByItems(s, held)
	}
	if repeat {
		sp.CurScene = newScene
	} else {
		g.toScene(sp, sp.ChannelId, newScene)
	}
	rsp.Status = 1
	rsp.UpdateItem = entryChanges
	if len(entryChanges) > 0 {
		s.SavePlayer()
	}
	rsp.Team = newScene.GetPbSceneTeam()
	rsp.DungeonData = info.DungeonData()
	for _, box := range boxes {
		rsp.TreasureBoxes = append(rsp.TreasureBoxes, box.TreasureBoxData())
	}
	return rsp
}
func (g *Game) DungeonRepeatEnter(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonRepeatEnterReq)
	rsp := &proto.DungeonRepeatEnterRsp{Status: proto.StatusCode_StatusCode_PlayerNotInDungeon}
	if cached, done := s.LifeActionReplay(msg.PacketId, req); done {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	if s.DungeonRun != nil {
		value := g.enterDungeon(s, &proto.DungeonEnterReq{DungeonId: s.DungeonRun.ID, Char1: req.Char1, Char2: req.Char2, Char3: req.Char3}, true)
		rsp.Status = value.Status
		rsp.Team = value.Team
		rsp.DungeonData = value.DungeonData
		rsp.UpdateItem = value.UpdateItem
		rsp.TreasureBoxes = value.TreasureBoxes
	}
	if rsp.Status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	g.send(s, msg.PacketId, rsp)
}
func (g *Game) dungeonContext(s *model.Player) (*ScenePlayer, *model.SceneDungeon, *model.DungeonRun) {
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil {
		return nil, nil, nil
	}
	sd, ok := sp.CurScene.(*model.SceneDungeon)
	if !ok || s.DungeonRun == nil || s.DungeonRun.ID != sd.Info.DungeonID || s.DungeonRun.Abandoned {
		return sp, nil, nil
	}
	return sp, sd, s.DungeonRun
}
func (g *Game) endDungeon(s *model.Player, now time.Time) proto.StatusCode {
	_, sd, run := g.dungeonContext(s)
	if run == nil || run.Started <= 0 {
		return proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	if run.Ended > 0 {
		if run.Won {
			return 1
		}
		return proto.StatusCode_StatusCode_DungeonCantReward
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil {
		return proto.StatusCode_StatusCode_CfgNotFound
	}
	elapsed := (now.UnixMilli() - run.Started) / 1000
	if run.Failed || elapsed < int64(gdconf.GetGameplayRules().MinimumDungeonSeconds) || cfg.FightTime > 0 && elapsed > int64(cfg.FightTime) {
		return proto.StatusCode_StatusCode_DungeonCantReward
	}
	for _, required := range cfg.MonsterIDs {
		found := false
		for _, kill := range run.AllKills() {
			if kill.Monster == uint32(required) {
				found = true
			}
		}
		if !found {
			return proto.StatusCode_StatusCode_DungeonCantReward
		}
	}
	run.Ended = now.UnixMilli()
	run.Won = true
	sd.Info.RunEnded = true
	sd.Info.LastRunDurationSeconds = elapsed
	for _, threshold := range []int32{cfg.StarTimer1, cfg.StarTimer2, cfg.StarTimer3} {
		if threshold > 0 && elapsed <= int64(threshold) {
			run.Star++
		}
	}
	g.send(s, 0, &proto.DungeonOpenFinalBoxNotice{Status: 1, DungeonId: run.ID})
	return 1
}
func (g *Game) DungeonOperate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonOperateReq)
	rsp := &proto.DungeonOperateRsp{Status: proto.StatusCode_StatusCode_PlayerNotInDungeon}
	defer g.send(s, msg.PacketId, rsp)
	_, sd, run := g.dungeonContext(s)
	if run == nil {
		return
	}
	now := time.Now()
	switch req.OperateType {
	case proto.DungeonOperateType_DungeonOperateType_Start:
		rsp.Status = s.StartDungeon(now, sd.Info)
	case proto.DungeonOperateType_DungeonOperateType_End:
		rsp.Status = g.endDungeon(s, now)
	default:
		rsp.Status = proto.StatusCode_StatusCode_BadReq
	}
	if run.Started > 0 {
		end := now.UnixMilli()
		if run.Ended > 0 {
			end = run.Ended
		}
		rsp.ConsumeTime = uint64(max(0, end-run.Started) / 1000)
		rsp.Star = run.Star
		if gdconf.AbyssSeasonForDungeon(run.ID, now) != 0 {
			rsp.ConsumeTime = uint64(max(0, end-run.Started))
		}
	}
}
func dungeonTasks(run *model.DungeonRun, cfg interface{ GetDengeonQuestID() int32 }) ([]*proto.Achieve, bool) {
	return dungeonTaskRows(run, cfg, false)
}

func dungeonTaskRows(run *model.DungeonRun, cfg interface{ GetDengeonQuestID() int32 }, includeOptional bool) ([]*proto.Achieve, bool) {
	out := []*proto.Achieve{}
	questID := cfg.GetDengeonQuestID()
	if questID == 0 {
		return out, true
	}
	quest := gdconf.GetDungeonQuestConfigure(uint32(questID))
	if quest == nil {
		return out, false
	}
	complete := true
	for _, rule := range quest.DungeonQuestGroupInfo {
		if !rule.Active && !includeOptional {
			continue
		}
		ach := gdconf.GetAchieveConfigure(uint32(rule.AchieveConditionID))
		count := uint64(0)
		if ach != nil && len(ach.Param) > 0 && uint32(ach.Param[0]) == run.ID {
			switch ach.NewAchieveCondition {
			case 41:
				if len(ach.Param) == 2 {
					for _, kill := range run.AllKills() {
						if kill.Tag == ach.Param[1] {
							count++
						}
					}
				}
			case 42:
				if len(ach.Param) == 2 {
					for _, kill := range run.AllKills() {
						if kill.Monster == uint32(ach.Param[1]) {
							count++
						}
					}
				}
			case 167:
				// This objective's second parameter is the configured reward
				// category: normal chests exclude ticket and final boss boxes.
				if len(ach.Param) == 2 {
					for boxID, opened := range run.Boxes {
						box := gdconf.GetTreasureBoxConfigure(boxID)
						if opened && box != nil && box.NewTreasureBoxRewardType == ach.Param[1] {
							count++
						}
					}
				}
			case 34:
				count = uint64(len(run.Coins))
			}
		}
		out = append(out, &proto.Achieve{AchieveId: uint32(rule.AchieveConditionID), Count: count})
		if rule.Active && (ach == nil || ach.CountParam <= 0 || count < uint64(ach.CountParam)) {
			complete = false
		}
	}
	return out, complete
}
func rewardPoolSpecs(id uint32, level uint32) ([]gdconf.GameplayReward, bool) {
	pool := gdconf.GetRewardPool(id)
	if pool == nil {
		return nil, false
	}
	out := []gdconf.GameplayReward{}
	for _, group := range pool.RewardPoolGroup {
		sub := gdconf.GetRewardItemPool(uint32(group.RewardPoolGroupID))
		if sub == nil {
			return nil, false
		}
		for _, r := range sub.RewardItemPoolGroup {
			if r.MinLevelLimit < 0 || r.MaxLevelLimit < r.MinLevelLimit {
				return nil, false
			}
			if level < uint32(r.MinLevelLimit) || level > uint32(r.MaxLevelLimit) {
				continue
			}
			if r.ItemID <= 0 || len(r.NeedItems) > 0 || r.ItemMinCount <= 0 || r.ItemMaxCount < r.ItemMinCount {
				return nil, false
			}
			out = append(out, gdconf.GameplayReward{ItemID: uint32(r.ItemID), Min: int64(r.ItemMinCount), Max: int64(r.ItemMaxCount)})
		}
	}
	return out, true
}
func (g *Game) settleDungeon(s *model.Player) (*proto.DungeonFinishRsp, []*proto.ItemDetail) {
	return g.settleDungeonAtBox(s, nil)
}

func (g *Game) settleDungeonAtBox(s *model.Player, box *model.TreasureBox) (*proto.DungeonFinishRsp, []*proto.ItemDetail) {
	fail := &proto.DungeonFinishRsp{Status: proto.StatusCode_StatusCode_DungeonCantReward}
	if s.DungeonRun != nil && s.DungeonRun.Receipt != nil {
		return s.DungeonRun.FinishResponse(), nil
	}
	_, sd, run := g.dungeonContext(s)
	if run == nil {
		return fail, nil
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil {
		return fail, nil
	}
	_, allTasks := dungeonHistoryTasks(s, run.Parent, run.ID)
	if !run.Won || run.Failed || run.Ended == 0 {
		return fail, nil
	}
	if cfg.NewConsumptionMode == 2 && !run.FeePaid && box == nil {
		return fail, nil
	}
	rules := gdconf.GetGameplayRules()
	specs := []gdconf.GameplayReward{}
	markQuest := false
	if override, exists := rules.Dungeons[run.ID]; exists {
		specs = override.Rewards
	} else if cfg.NewMissionType == 7 {
		var err error
		specs, err = trainingRewardSpecs(cfg)
		if err != nil {
			reportRewardFailure("training final chest", err)
			fail.Status = proto.StatusCode_StatusCode_CfgNotFound
			return fail, nil
		}
	} else if cfg.RewardID > 0 && allTasks && sd.Info.TaskFinishReward != proto.RewardStatus_RewardStatus_Reward {
		basic, ok := db.GetGameBasic(s.UserId)
		if !ok {
			return fail, nil
		}
		var valid bool
		specs, valid = rewardPoolSpecs(uint32(cfg.RewardID), s.CurrentLevel(basic.Level))
		if !valid {
			fail.Status = proto.StatusCode_StatusCode_CfgNotFound
			return fail, nil
		}
		markQuest = true
	}
	if run.Plan == nil {
		stacks, gear, err := model.PrepareGameplayItems(specs, rand.Int64N)
		if err != nil {
			reportRewardFailure("dungeon settlement", err)
			fail.Status = proto.StatusCode_StatusCode_CfgNotFound
			return fail, nil
		}
		run.Plan = model.NewDungeonDrop(0, stacks, gear)
	}
	stacks := append([]model.LifeBalance{}, run.Plan.Stacks...)
	gear := run.Plan.Gear()
	for _, drop := range run.Drops {
		a, b := drop.PickedRewards()
		stacks = append(stacks, a...)
		gear = append(gear, b...)
	}
	if err := model.ValidateGameplayRewardGear(gear); err != nil {
		reportRewardFailure("unclaimed dungeon settlement", err)
		fail.Status = proto.StatusCode_StatusCode_CfgNotFound
		return fail, nil
	}

	plan := model.NewDungeonDrop(0, stacks, gear)
	var costs map[uint32]int64
	if !run.FeePaid && (cfg.NewConsumptionMode == 2 || cfg.NewConsumptionMode == 4) {
		var err error
		costs, err = dungeonFee(cfg)
		if err != nil || len(costs) > 0 && len(stacks)+len(gear) == 0 {
			fail.Status = proto.StatusCode_StatusCode_CfgNotFound
			return fail, nil
		}
	}
	var rsp *proto.DungeonFinishRsp
	questChanged := map[uint32]bool{}
	_, changed, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		info := p.GetDungeonModel().GetDungeonInScene(run.Parent, run.ID)
		out, items := p.CompleteDungeon(time.Now(), info, costs, plan, allTasks, markQuest)
		if out.Status != 1 {
			return nil, nil, out.Status
		}
		_, questItems, code := questDungeonCompletion(p, run, questChanged)
		if code != 1 {
			return nil, nil, code
		}
		rsp = out
		return out.Rewards, append(items, questItems...), 1
	})
	if status != 1 {
		fail.Status = status
		return fail, nil
	}
	g.questNotice(s, questChanged, nil)
	return rsp, changed
}
func (g *Game) DungeonFinish(s *model.Player, msg *alg.GameMsg) {
	// The PC client sends this automatically on victory, before looting or
	// opening the final training chest. Acknowledge completion, but charge and
	// grant the training reward only when that chest is opened.
	if _, sd, run := g.dungeonContext(s); run != nil && run.Receipt == nil {
		if cfg := gdconf.GetDungeonConfigure(run.ID); cfg != nil && cfg.NewMissionType == 7 {
			rsp := &proto.DungeonFinishRsp{Status: proto.StatusCode_StatusCode_DungeonCantReward}
			if run.Won && !run.Failed && run.Ended > 0 {
				rsp.Status, rsp.SceneId, rsp.DungeonData = 1, run.Parent, sd.Info.DungeonData()
			}
			g.send(s, msg.PacketId, rsp)
			return
		}
	}
	rsp, items := g.settleDungeon(s)
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 && rsp.DungeonData != nil && gdconf.AbyssSeasonForDungeon(rsp.DungeonData.DungeonId, time.Now()) != 0 {
		g.journeyAbyssNotice(s)
	}
	if items != nil {
		g.notifyDungeonRewards(s, items)
	}
}
func (g *Game) DungeonExit(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.DungeonExitRsp{Status: proto.StatusCode_StatusCode_PlayerNotInDungeon}
	var transfer func()
	var storedWorldGear []*proto.ItemDetail
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if transfer != nil {
			g.worldTempStoreNotice(s, storedWorldGear)
			transfer()
		}
	}()
	sp, sd, run := g.dungeonContext(s)
	if run == nil {
		if s.DungeonRun != nil && s.DungeonRun.Exited {
			rsp.Status = 1
			rsp.SceneId = s.DungeonRun.Parent
		}
		return
	}
	if sp.LastScene == nil {
		return
	}
	if sd.Info.ExitTimes == math.MaxUint32 {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	if s.WorldTemp != nil && len(s.WorldTemp.Items) > 0 && gdconf.IsMainCityScene(sp.LastScene.GetSceneId()) {
		// A real exit may return to town with equipment carried in from the
		// world. Commit that transfer with this exit, without settling or
		// granting the abandoned dungeon's own independent reward ledger.
		destination, err := g.getWordInfo().getChannel(sp.LastScene.GetSceneId(), sp.ChannelId)
		if err != nil || destination == nil || sp.Player != s || sp.LastScene.GetSceneId() != run.Parent {
			rsp.Status = proto.StatusCode_StatusCode_SceneChannelNotExist
			return
		}
		_, storedWorldGear, rsp.Status = s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			checkpointDungeonObjectives(shadow)
			shadow.GetDungeonModel().GetDungeonInScene(run.Parent, run.ID).ExitTimes++
			shadow.DungeonRun.Exited = true
			if shadow.DungeonRun.Receipt == nil {
				shadow.DungeonRun.Abandoned = true
			}
			return shadow.StoreWorldTemp()
		})
		if rsp.Status != 1 {
			return
		}
	} else {
		_, _, rsp.Status = s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			info := checkpointDungeonObjectives(shadow)
			info.ExitTimes++
			shadow.DungeonRun.Exited = true
			if shadow.DungeonRun.Receipt == nil {
				shadow.DungeonRun.Abandoned = true
			}
			return nil, nil, 1
		})
		if rsp.Status != 1 {
			return
		}
	}
	rsp.Status = 1
	rsp.SceneId = run.Parent
	previous := sp.LastScene
	transfer = func() { g.toScene(sp, sp.ChannelId, previous) }
}
func (g *Game) DungeonTaskFinishReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonTaskFinishRewardReq)
	rsp := &proto.DungeonTaskFinishRewardRsp{Status: proto.StatusCode_StatusCode_DungeonCantReward}
	defer g.send(s, msg.PacketId, rsp)
	run := s.DungeonRun
	if run == nil || run.ID != req.DungeonId || run.Abandoned {
		return
	}
	info := s.GetDungeonModel().GetDungeonInScene(run.Parent, run.ID)
	if info.TaskFinishReward == proto.RewardStatus_RewardStatus_Reward {
		rsp.Status = 1
		return
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil || cfg.RewardID <= 0 {
		return
	}
	_, all := dungeonHistoryTasks(s, run.Parent, run.ID)
	if !all || run.Receipt == nil {
		return
	}
	basic, ok := db.GetGameBasic(s.UserId)
	if !ok {
		return
	}
	specs, valid := rewardPoolSpecs(uint32(cfg.RewardID), s.CurrentLevel(basic.Level))
	if !valid {
		return
	}
	stacks, gear, e := model.PrepareGameplayItems(specs, rand.Int64N)
	if e != nil {
		reportRewardFailure("dungeon task reward", e)
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	grant, changed, status := s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		current := p.GetDungeonModel().GetDungeonInScene(run.Parent, run.ID)
		if current.TaskFinishReward == proto.RewardStatus_RewardStatus_Reward {
			return nil, nil, 1
		}
		return p.GameplayTransaction(nil, stacks, gear, func() {
			current.TaskFinishReward = proto.RewardStatus_RewardStatus_Reward
			current.AllTaskFinished = true
		})
	})
	rsp.Status = status
	rsp.Rewards = grant
	if status == 1 {
		g.notifyDungeonRewards(s, changed)
	}
}
func (g *Game) DungeonStarReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonStarRewardReq)
	rsp := &proto.DungeonStarRewardRsp{Status: proto.StatusCode_StatusCode_DungeonCantReward}
	defer g.send(s, msg.PacketId, rsp)
	run := s.DungeonRun
	if run == nil || run.ID != req.DungeonId || run.Receipt == nil || run.Abandoned {
		return
	}
	info := s.GetDungeonModel().GetDungeonInScene(run.Parent, run.ID)
	if info.StarReward == proto.RewardStatus_RewardStatus_Reward {
		rsp.Status = 1
		return
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil || cfg.StarRewardID <= 0 || run.Star == 0 {
		return
	}
	basic, ok := db.GetGameBasic(s.UserId)
	if !ok {
		return
	}
	specs, valid := rewardPoolSpecs(uint32(cfg.StarRewardID), s.CurrentLevel(basic.Level))
	if !valid {
		return
	}
	stacks, gear, err := model.PrepareGameplayItems(specs, rand.Int64N)
	if err != nil {
		reportRewardFailure("dungeon star reward", err)
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	grant, changed, status := s.GameplayTransaction(nil, stacks, gear, func() { info.StarReward = proto.RewardStatus_RewardStatus_Reward })
	rsp.Status = status
	rsp.Rewards = grant
	if status == 1 {
		g.notifyDungeonRewards(s, changed)
	}
}
func (g *Game) DungeonSweep(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DungeonSweepReq)
	rsp := &proto.DungeonSweepRsp{Status: proto.StatusCode_StatusCode_DungeonCantReward}
	if cached, done := s.LifeActionReplay(msg.PacketId, req); done {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
	}()
	cfg := gdconf.GetDungeonConfigure(req.DungeonId)
	if cfg == nil || !cfg.IsCanSweep || cfg.NewMissionType != 7 {
		return
	}
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.CurScene == nil {
		return
	}
	basic, known := db.GetGameBasic(s.UserId)
	if !known || s.CurrentLevel(basic.Level) < uint32(cfg.NeedPlayerLevel) || !s.CanEnterDungeon(sp.CurScene.GetSceneId(), req.DungeonId) {
		return
	}
	scene := sp.CurScene.GetSceneId()
	if _, world := sp.CurScene.(*model.ScenePlayerInfo); !world {
		return
	}
	var changed []*proto.ItemDetail
	rsp.Rewards, changed, rsp.Status = s.QuestRewardSnapshot(func(next *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return settleMaterialSweep(next, cfg, scene)
	})
	if rsp.Status == 1 {
		g.notifyCommittedRewards(s, changed)
	}
}
func (g *Game) CollectCoin(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CollectCoinReq)
	rsp := &proto.CollectCoinRsp{Status: proto.StatusCode_StatusCode_PlayerNotInDungeon, CoinIndex: req.CoinIndex}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == 1 {
			g.dungeonTaskNotice(s)
		}
	}()
	_, _, run := g.dungeonContext(s)
	if run == nil || run.Started == 0 || run.Exited || len(run.Coins) > 10000 {
		return
	}
	scene := gdconf.GetDungeonSceneInfo(run.ID)
	known := false
	if scene != nil {
		for _, coin := range scene.Info.GetCoinInfos() {
			if coin.Index >= 0 && uint32(coin.Index) == req.CoinIndex {
				known = true
				break
			}
		}
	}
	if !known {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	if run.Coins[req.CoinIndex] {
		rsp.Status = 1
		return
	}
	_, _, rsp.Status = s.WorldRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		info := checkpointDungeonObjectives(staged)
		staged.DungeonRun.Coins[req.CoinIndex] = true
		if info != nil && !slices.Contains(info.Coins, req.CoinIndex) {
			info.Coins = append(info.Coins, req.CoinIndex)
			slices.Sort(info.Coins)
		}
		refreshDungeonUniqueObjectives(staged, info)
		return nil, nil, 1
	})
}

// The native dungeon objective panel consumes normal AchieveNotice counts.
// Send committed run counters after the action response; no reward is granted
// here, and a retransmission only reprojects the same unique events.
func (g *Game) dungeonTaskNotice(s *model.Player) {
	_, _, run := g.dungeonContext(s)
	if run == nil || run.Started == 0 {
		return
	}
	cfg := gdconf.GetDungeonConfigure(run.ID)
	if cfg == nil {
		return
	}
	tasks, _ := dungeonHistoryTasks(s, run.Parent, run.ID)
	if len(tasks) > 0 {
		g.send(s, 0, &proto.AchieveNotice{Status: 1, Achieves: tasks})
	}
}
