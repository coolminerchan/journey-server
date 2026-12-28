package game

import (
	"fmt"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"time"
)

func (g *Game) CookingFood(s *model.Player, msg *alg.GameMsg) {
	g.production(s, msg, 1, msg.Body.(*proto.CookingFoodReq).FoodId)
}
func (g *Game) MakeProp(s *model.Player, msg *alg.GameMsg) {
	g.production(s, msg, 3, msg.Body.(*proto.MakePropReq).MakeId)
}
func (g *Game) Sewing(s *model.Player, msg *alg.GameMsg) {
	g.production(s, msg, 5, msg.Body.(*proto.SewingReq).SewingId)
}

func recipeAvailable(s *model.Player, kind proto.LifeType, r *gdconf.LifeRecipe, now time.Time) bool {
	if !r.IsShow {
		return false
	}
	// Reopen only the selected event recipe with its original profession and output.
	// A matching output item, another profession or FullAccess is not authority.
	windows := []string{r.OpeningTime, r.ClosingTime}
	if kind == proto.LifeType_LifeType_Cooking && r.ID == 6029 && r.GetItemID == 6029 && gdconf.HotpotMaterialsEnabled() {
		windows = nil
	}
	if kind == proto.LifeType_LifeType_Handicraft && r.ID == 6018 && r.GetItemID == 6018 && gdconf.SakuraMaterialsEnabled(now) {
		windows = nil
	}
	for i, value := range windows {
		if value == "" {
			continue
		}
		var at time.Time
		var err error
		for _, format := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006/01/02 15:04:05"} {
			at, err = time.ParseInLocation(format, value, time.FixedZone("Game", 8*60*60))
			if err == nil {
				break
			}
		}
		if err != nil || i == 0 && now.Before(at) || i == 1 && !now.Before(at) {
			return false
		}
	}
	if r.NeedShowbookItemID == 0 && r.NeedFormulaItemID == 0 || model.FullAccess() {
		return true
	}
	// Some sewing recipes explicitly name the owned outfit as their formula
	// prerequisite (not a consumed recipe book). Honor that configured identity.
	owned := func(id uint32) bool {
		if id == 0 {
			return true
		}
		if s.Item == nil {
			return false
		}
		if item := s.Item.ItemBaseInfo[id]; item != nil && item.Num > 0 {
			return true
		}
		for _, outfit := range s.Item.ItemFashionMap {
			if outfit != nil && (outfit.ItemId == id || outfit.OutfitId == id) {
				return true
			}
		}
		return false
	}
	if r.NeedFormulaItemID > 0 && owned(r.NeedFormulaItemID) && owned(r.NeedShowbookItemID) {
		return true
	}
	// A successful recorded production achievement is evidence for this recipe.
	// Merely possessing its output is not evidence of a learned formula.
	for _, reward := range r.Rewards() {
		for _, id := range s.GetLifeInfo(kind).GetLifeAchieve().GetRewardedLifeAchieveIdLst() {
			if id == reward.AchieveConditionID {
				return true
			}
		}
		for _, record := range s.GetLifeInfo(kind).GetLifeAchieve().GetLifeAchieve_() {
			if record.AchieveId == reward.AchieveConditionID && record.Count > 0 {
				return true
			}
		}
	}
	return false
}

func (g *Game) production(s *model.Player, msg *alg.GameMsg, kind proto.LifeType, id uint32) {
	g.productionWithRandom(s, msg, kind, id, rand.Float64)
}

func (g *Game) productionWithRandom(s *model.Player, msg *alg.GameMsg, kind proto.LifeType, id uint32, random func() float64) {
	g.settleLife(s)
	rsp := &proto.HandicraftRsp{Status: proto.StatusCode_StatusCode_CfgNotFound}
	var notice *proto.PackNotice
	before := s.GetLifeInfo(kind)
	defer func() {
		switch kind {
		case 1:
			g.send(s, msg.PacketId, &proto.CookingFoodRsp{Status: rsp.Status, LifeCommonResult: rsp.LifeCommonResult})
		case 3:
			g.send(s, msg.PacketId, &proto.MakePropRsp{Status: rsp.Status, LifeCommonResult: rsp.LifeCommonResult})
		case 5:
			g.send(s, msg.PacketId, &proto.SewingRsp{Status: rsp.Status, LifeCommonResult: rsp.LifeCommonResult})
		default:
			g.send(s, msg.PacketId, rsp)
		}
		if notice != nil {
			g.send(s, 0, notice)
			life := s.GetLifeInfo(kind)
			if delta := model.LifeProgressDelta(before, life); delta != nil {
				g.send(s, 0, &proto.LifeAchieveNotice{Status: 1, LifeAchieves: []*proto.LifeAchieve{delta}})
			}
			g.send(s, 0, &proto.LifeProficiencyNotice{Status: 1, LifeProficiency: &proto.LifeProficiency{LifeType: kind, ProficiencyValue: life.GetLifeBaseInfo().GetProficiencyValue()}})
		}
	}()
	c := gdconf.GetLifeConfig(kind)
	if c == nil {
		return
	}
	r := c.Recipes[id]
	if r == nil || r.GetItemID == 0 || r.NeedTime < 0 || r.NeedTime > 3600 || r.NeedItemCount < 0 {
		return
	}
	if !recipeAvailable(s, kind, r, time.Now()) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	output := gdconf.GetItemConfigure(r.GetItemID)
	if output == nil {
		return
	}
	recipe := &model.HandicraftRecipe{Kind: kind, ID: id, MinLevel: r.Level(), EnergyID: r.NeedItemID, Energy: r.NeedItemCount, OutputID: r.GetItemID, OutputTag: proto.EBagItemTag(output.NewBagItemTag), SuccessRate: r.SuccessfulProbability, Process: r.Process(), Duration: time.Duration(r.NeedTime) * time.Second, Materials: map[uint32]int64{}}
	if recipe.OutputTag == proto.EBagItemTag_EBagItemTag_Fashion {
		recipe.Fashion = model.ProductionFashion(r.GetItemID)
		recipe.FashionSlotLimit = model.GiftGlobalLimit("Fashion_ColoringPlan_Count", 0)
		if recipe.Fashion == nil {
			return
		}
	}
	for _, material := range r.Materials() {
		mid, count := material.ItemID, material.ItemCount
		if mid == 0 {
			mid, count = material.FoodItemID, material.FoodItemCount
		}
		if mid == 0 || count <= 0 || count > 1<<31 {
			return
		}
		recipe.Materials[mid] += count
	}
	effects := model.HandicraftEffects{}
	for _, learned := range s.GetLifeInfo(kind).GetLifeSkill().GetLifeSkillInfo() {
		l := c.Skills[learned.SkillId][learned.Lv]
		if l == nil {
			continue
		}
		switch l.NewLifeSpellEffectType {
		case 0, 7, 17, 18:
			effects.SuccessAdd += l.SpellParam1
		case 1, 6, 21:
			effects.ProcessAdd += l.SpellParam1
		case 4, 22, 25:
			effects.MaterialReduction += l.SpellParam1
		case 8:
			if !recipe.Process {
				effects.MaterialReduction += l.SpellParam1
			}
		case 10, 23, 26:
			effects.RestoreEnergy += int64(l.SpellParam1)
		case 9, 24:
			effects.ReturnChance += l.SpellParam1
			effects.ReturnCount += int64(l.SpellParam2)
		case 3:
			if !recipe.Process {
				effects.ExtraChance += l.SpellParam1
			}
		case 5:
			if kind == 1 && !recipe.Process && g.nearCampFire(s, time.Now()) {
				effects.SuccessAdd += l.SpellParam1
			}
		}
	}
	if effects.RestoreEnergy > recipe.Energy {
		effects.RestoreEnergy = recipe.Energy
	}
	questChanged := map[uint32]bool{}
	var questItems []*proto.ItemDetail
	_, _, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		rsp, notice = p.Handicraft(msg.PacketId, recipe, effects, time.Now(), random)
		if rsp.Status != 1 {
			return nil, nil, rsp.Status
		}
		if notice != nil && rsp.LifeCommonResult != nil {
			if kind == proto.LifeType_LifeType_Cooking && !rsp.LifeCommonResult.IsSuccess {
				if code := cookingFailureDish(p, msg.PacketId, rsp, notice, questChanged); code != 1 {
					return nil, nil, code
				}
			}
			p.RecordProduction(kind, r, rsp.LifeCommonResult)
			if kind == proto.LifeType_LifeType_Cooking && rsp.LifeCommonResult.IsSuccess {
				_, items, code := applyQuestEvent(p, questEvent{Kind: 168, Param: id, Amount: 1, Key: fmt.Sprintf("cooking/%s/%d", s.LoginUUID, msg.PacketId)}, questChanged)
				if code != 1 {
					return nil, nil, code
				}
				questItems = items
			}
			if rsp.LifeCommonResult.IsSuccess && (kind == 1 || kind == 5) {
				var count uint32
				for _, item := range rsp.LifeCommonResult.ResultItems {
					base := item.GetMainItem().GetBaseItem()
					if base.GetItemId() == r.GetItemID && base.GetNum() > 0 && base.GetNum() <= 1000000 {
						count += uint32(base.Num)
					}
				}
				condition := int32(20)
				if kind == 5 {
					condition = 57
				}
				_, delta, code := delegateGains(p, condition, map[uint32]uint32{r.ID: count}, questChanged)
				if code != 1 {
					return nil, nil, code
				}
				questItems = append(questItems, delta...)
			}
		}
		return nil, nil, 1
	})
	if status != 1 {
		rsp = &proto.HandicraftRsp{Status: status}
		notice = nil
		return
	}
	g.questNotice(s, questChanged, questItems)
}
