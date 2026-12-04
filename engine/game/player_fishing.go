package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math"
	"math/rand/v2"
	"sort"
	"time"
)

func (g *Game) sendLifeProgress(s *model.Player, kind proto.LifeType, before *proto.GetLifeInfoRsp) {
	life := s.GetLifeInfo(kind)
	if delta := model.LifeProgressDelta(before, life); delta != nil {
		g.send(s, 0, &proto.LifeAchieveNotice{Status: 1, LifeAchieves: []*proto.LifeAchieve{delta}})
	}
	g.send(s, 0, &proto.LifeProficiencyNotice{Status: 1, LifeProficiency: &proto.LifeProficiency{LifeType: kind, ProficiencyValue: life.GetLifeBaseInfo().GetProficiencyValue()}})
}
func (g *Game) settleFishing(s *model.Player, now time.Time) {
	if s.Fishing == nil || s.Fishing.Pending == nil || s.Fishing.Pending.Ends > now.UnixMilli() {
		return
	}
	before := s.GetLifeInfo(2)
	questChanged := map[uint32]bool{}
	granted, changed, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		counts := map[uint32]uint32{}
		for _, fish := range p.Fishing.Pending.Fish {
			counts[fish.ID]++
		}
		items, delta, code, finished := p.FinishFishing(now)
		if !finished || code != 1 {
			return nil, nil, code
		}
		a, b, code := delegateGains(p, 28, counts, questChanged)
		return append(items, a...), append(delta, b...), code
	})
	if status != 1 {
		return
	} // Pending cast and its rewards remain intact for a later retry.
	g.send(s, 0, &proto.FishingResultNotice{Status: 1, Items: granted})
	g.send(s, 0, &proto.PackNotice{Status: 1, Items: changed})
	g.sendLifeProgress(s, 2, before)
	g.questNotice(s, questChanged, nil)
}
func (g *Game) Fishing(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.FishingReq)
	rsp := &proto.FishingRsp{Status: proto.StatusCode_StatusCode_CfgNotFound, IsCancel: req.IsCancel}
	if old, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if old != nil {
			g.send(s, msg.PacketId, old)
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
	now := time.Now()
	g.settleFishing(s, now)
	if req.IsCancel {
		var changed []*proto.ItemDetail
		_, changed, rsp.Status = s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			items, code := p.CancelFishing()
			return nil, items, code
		})
		if rsp.Status == 1 && len(changed) > 0 {
			g.send(s, 0, &proto.PackNotice{Status: 1, Items: changed})
		}
		return
	}
	if s.Fishing != nil && s.Fishing.Pending != nil {
		rsp.Status = proto.StatusCode_StatusCode_IsFishing
		return
	}
	scene := g.getWordInfo().getScenePlayer(s)
	if scene == nil || scene.CurScene == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		return
	}
	if _, inside := scene.CurScene.(*model.SceneDungeon); inside {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	cfg := gdconf.GetFishingConfig()
	lifeCfg := gdconf.GetLifeConfig(2)
	rules := gdconf.GetGameplayRules()
	if cfg == nil || lifeCfg == nil || !cfg.Ponds[req.FishingPondId] {
		return
	}
	level := s.GetLifeInfo(2).GetLifeBaseInfo().GetLevel()
	minLevel, ok := rules.Fishing.BaitLevels[req.FishingBoxId]
	if !ok {
		return
	}
	if level < minLevel {
		rsp.Status = proto.StatusCode_StatusCode_LifeLvNotEnough
		return
	}
	bait := gdconf.GetItemConfigure(req.FishingBoxId)
	if bait == nil || bait.NewBagItemTag != 15 {
		return
	}
	var rod *model.ItemWeaponInfo
	if s.Item != nil {
		for id, candidate := range s.Item.ItemWeaponMap {
			if candidate == nil || candidate.ItemBaseInfo == nil || candidate.InstanceId != id || (id != req.FishingRodId && candidate.WeaponId != req.FishingRodId) {
				continue
			}
			conf := gdconf.GetWeaponAllInfo(candidate.WeaponId)
			if conf == nil || conf.WeaponInfo == nil || conf.WeaponInfo.NewWeaponType != 18 {
				continue
			}
			if id == req.FishingRodId {
				rod = candidate
				break
			}
			if candidate.Durability > 0 && (rod == nil || id < rod.InstanceId) {
				rod = candidate
			}
		}
	}
	if rod == nil || rod.Durability == 0 {
		rsp.Status = proto.StatusCode_StatusCode_ItemNotEnough
		return
	}
	energy := lifeCfg.Levels[level]
	if energy == nil || energy.NeedItemID == 0 || energy.NeedItemCount < 0 {
		return
	}
	day := true
	if g.worldTask != nil && model.OneSTickCount > 0 {
		h := g.worldTask.Hour()
		day = h >= 6 && h < 18
	} else {
		h := now.In(time.FixedZone("Game", 8*3600)).Hour()
		day = h >= 6 && h < 18
	}
	cast, e := makeFishingCast(s, level, uint32(bait.Quality), day, now, rand.Float64)
	if e != nil {
		return
	}
	cast.Rod = rod.InstanceId
	cast.Response.FishingEventResult.CostEndurance = min(rod.Durability, cast.Response.FishingEventResult.CostEndurance)
	costs := map[uint32]int64{req.FishingBoxId: 1}
	if energy.NeedItemCount > 0 {
		costs[energy.NeedItemID] += energy.NeedItemCount
	}
	_, items, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		delta, code := p.BeginFishing(cast, costs)
		return nil, delta, code
	})
	rsp.Status = status
	if status != 1 {
		return
	}
	rsp = model.CloneFishingResponse(cast)
	g.send(s, 0, &proto.PackNotice{Status: 1, Items: items})
}
func makeFishingCast(s *model.Player, level, baitQuality uint32, day bool, now time.Time, random func() float64) (*model.FishingCast, error) {
	cfg, rules := gdconf.GetFishingConfig(), gdconf.GetGameplayRules()
	if cfg == nil || rules.Validate() != nil {
		return nil, errFishingConfig
	}
	success, extra, timeReduction := rules.Fishing.Success, 0.0, 0.0
	sizeBoost := map[int32]float64{}
	for _, skill := range s.GetLifeInfo(2).GetLifeSkill().GetLifeSkillInfo() {
		l := gdconf.GetLifeConfig(2).Skills[skill.SkillId][skill.Lv]
		if l == nil {
			continue
		}
		switch l.NewLifeSpellEffectType {
		case 11:
			success += l.Param1
		case 12:
			extra += l.Param1
		case 13:
			timeReduction += l.Param1
		case 14, 15, 16:
			sizeBoost[l.NewLifeSpellEffectType-13] += l.Param1
		}
	}
	seconds := uint32(max(1, math.Ceil(float64(rules.Fishing.Seconds)*(1-min(.9, max(0, timeReduction))))))
	candidates := []*gdconf.FishInfo{}
	weights := []float64{}
	total := 0.0
	ids := []uint32{}
	for id := range cfg.Fish {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool { return ids[a] < ids[b] })
	for _, id := range ids {
		fish := cfg.Fish[id]
		if !fish.IsShow || fish.NeedLevel > level || fish.NeedShowbookItemID != 0 && !model.FullAccess() || fish.NewDayType != 2 && (fish.NewDayType == 0) != day || fish.MinSize < 0 || fish.MaxSize < fish.MinSize {
			continue
		}
		item := gdconf.GetItemConfigure(fish.ItemID)
		if item == nil || item.NewBagItemTag != 13 && item.NewBagItemTag != 8 {
			continue
		}
		weight := 1.0
		if override, exists := rules.Fishing.FishWeights[id]; exists {
			weight = override
		}
		weight *= 1 + sizeBoost[fish.NewSizeType]
		weight *= 1 + float64(baitQuality)*float64(fish.NeedLevel)/10
		if weight <= 0 {
			continue
		}
		total += weight
		candidates = append(candidates, fish)
		weights = append(weights, weight)
	}
	if len(candidates) == 0 || total <= 0 {
		return nil, errFishingConfig
	}
	result := &proto.FishingEventResult{CostTime: seconds}
	appendEvent := func(id uint32) bool {
		event := cfg.Events[id]
		if event == nil || len(event.FishingEventItems) == 0 {
			return false
		}
		n := min(int(random()*float64(len(event.FishingEventItems))), len(event.FishingEventItems)-1)
		part := event.FishingEventItems[n]
		result.FishingEventList = append(result.FishingEventList, &proto.FishingEventMsg{ID: id, Index: part.Index})
		if part.NewFishEventType == 0 && part.Param1 < 0 {
			result.CostEndurance += uint32(-part.Param1)
		}
		if part.NewFishEventType == 2 {
			success += part.Param1
		}
		if part.NewFishEventType == 3 {
			extra += part.Param1
		}
		return true
	}
	if !appendEvent(100) || !appendEvent(200) {
		return nil, errFishingConfig
	}
	if random() < 0.5 && !appendEvent(240) {
		return nil, errFishingConfig
	}
	if !appendEvent(300) {
		return nil, errFishingConfig
	}
	cast := &model.FishingCast{Ends: now.Add(time.Duration(seconds) * time.Second).UnixMilli(), Day: day, Response: &proto.FishingRsp{Status: 1, FishingEventResult: result}}
	if random() < min(1, max(0, success)) {
		n := 1
		if random() < min(1, max(0, extra)) {
			n++
		}
		for i := 0; i < n; i++ {
			value := random() * total
			selected := len(candidates) - 1
			for index, w := range weights {
				value -= w
				if value < 0 {
					selected = index
					break
				}
			}
			fish := candidates[selected]
			length := fish.MinSize + float32(random())*(fish.MaxSize-fish.MinSize)
			tag := proto.EBagItemTag(gdconf.GetItemConfigure(fish.ItemID).NewBagItemTag)
			cast.Fish = append(cast.Fish, model.FishingCatch{ID: fish.ItemID, Length: length, Size: fish.NewSizeType, Tag: tag})
			result.FishInfos = append(result.FishInfos, &proto.FishData{ID: fish.ItemID, Length: length})
		}
	} else {
		result.FishInfos = nil
		result.CostEndurance = 0
		result.FishingEventList = result.FishingEventList[:len(result.FishingEventList)-1]
		if first := result.FishingEventList[0]; first.Index == 1 {
			first.Index = 3
		}
	}
	return cast, nil
}

type fishingConfigError struct{}

func (fishingConfigError) Error() string { return "invalid local fishing configuration" }

var errFishingConfig error = fishingConfigError{}
