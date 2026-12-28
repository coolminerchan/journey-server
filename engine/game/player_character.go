package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/constant"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"math"
)

func (g *Game) GetAllCharacterEquip(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.GetAllCharacterEquipRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Items:  make([]*proto.ItemDetail, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func levelMaterialCosts(ids []string, nums []int64) (map[uint32]int64, int32, bool) {
	if len(nums) > len(ids) {
		return nil, 0, false
	}
	costs := make(map[uint32]int64)
	var exp int64
	for i, n := range nums {
		if n == 0 {
			continue
		}
		id := alg.S2U32(ids[i])
		unit := int64(constant.ItemAddExp[id])
		if n < 0 || unit == 0 || n > (math.MaxInt32-exp)/unit {
			return nil, 0, false
		}
		costs[id] += n
		exp += n * unit
	}
	if gold := exp / 50; gold > 0 {
		costs[constant.CurrencyGold] += gold
	}
	return costs, int32(exp), exp > 0
}

func (g *Game) CharacterLevelUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterLevelUpReq)
	rsp := &proto.CharacterLevelUpRsp{Status: proto.StatusCode_StatusCode_BadReq, CharId: req.CharId}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	ids := gdconf.GetGlobalConfigConfigure(constant.CharacterLevelUpNeedItem)
	if ids == nil {
		return
	}
	costs, gain, ok := levelMaterialCosts(ids.Values, req.Nums)
	if !ok {
		return
	}
	var changed []*proto.ItemDetail
	_, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		c := p.GetCharacterModel().GetCharacterInfo(req.CharId)
		conf := gdconf.GetCharacterAll(req.CharId)
		if c == nil || conf == nil || conf.CharacterInfo == nil {
			return nil, nil, proto.StatusCode_StatusCode_CharacterPlaced
		}
		c.UpMaxLevel()
		if c.Level >= c.MaxLevel || c.Exp > uint32(math.MaxInt32-gain) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		growth := conf.CharacterInfo.GetGrowthLevelID()
		if gdconf.GetCharacterLevelMap(growth)[c.Level] == nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		level, exp := gdconf.AddCharacterExp(growth, int32(c.Exp)+gain, c.Level, c.MaxLevel)
		return p.LifeTransaction(costs, nil, func() { c.Level, c.Exp = level, exp })
	})
	if rsp.Status == proto.StatusCode_StatusCode_Ok {
		c := s.GetCharacterModel().GetCharacterInfo(req.CharId)
		rsp.Level, rsp.Exp = c.Level, c.Exp
		g.PackNoticeByItems(s, changed)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateCharacterLv, req.CharId)
	}
}

func (g *Game) CharacterLevelBreak(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterLevelBreakReq)
	rsp := &proto.CharacterLevelBreakRsp{Status: proto.StatusCode_StatusCode_BadReq, CharId: req.CharId}
	if g.mpReplay(s, msg, rsp) {
		return
	}
	defer g.mpActionReply(s, msg, rsp)
	var changed []*proto.ItemDetail
	_, changed, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		c := p.GetCharacterModel().GetCharacterInfo(req.CharId)
		conf := gdconf.GetCharacterAll(req.CharId)
		if c == nil || conf == nil {
			return nil, nil, proto.StatusCode_StatusCode_CharacterPlaced
		}
		c.UpMaxLevel()
		if int(c.BreakLevel) >= len(conf.LevelRules) || c.Level != c.MaxLevel {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		rule := conf.LevelRules[c.BreakLevel]
		if uint32(rule.GetTopLevel()) != c.MaxLevel || uint32(rule.GetTopMaxLevel()) <= c.MaxLevel {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		costs := make(map[uint32]int64)
		for _, need := range rule.RuleNeedItem {
			if need.GetNeedItemID() <= 0 || need.GetNeedItemCount() <= 0 {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			costs[uint32(need.NeedItemID)] += int64(need.NeedItemCount)
		}
		return p.LifeTransaction(costs, nil, func() { c.BreakLevel++; c.MaxLevel = uint32(rule.GetTopMaxLevel()) })
	})
	if rsp.Status == proto.StatusCode_StatusCode_Ok {
		c := s.GetCharacterModel().GetCharacterInfo(req.CharId)
		rsp.Level, rsp.Exp, rsp.MaxLevel = c.Level, c.Exp, c.MaxLevel
		g.PackNoticeByItems(s, changed)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateCharacterBreakLv, req.CharId)
	}
}

func (g *Game) OutfitPresetUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitPresetUpdateReq)
	rsp := &proto.OutfitPresetUpdateRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		CharId: req.CharId,
		Preset: nil,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(
			s, proto.SceneActionType_SceneActionType_UpdateFashion, req.CharId)
	}()
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		log.Game.Warnf("保存角色预设装扮失败,角色%v不存在", req.CharId)
		return
	}
	if req.Preset == nil || req.Preset.OutfitHideInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	outfitPreset := characterInfo.GetOutfitPreset(req.Preset.PresetIndex)
	defer func() {
		rsp.Preset = outfitPreset.OutfitPreset()
	}()

	for _, v := range [][2]uint32{
		{outfitPreset.Hat, req.Preset.Hat}, {outfitPreset.Hair, req.Preset.Hair},
		{outfitPreset.Clothes, req.Preset.Clothes}, {outfitPreset.Ornament, req.Preset.Ornament},
	} {
		if v[1] != 0 && v[0] != v[1] && s.OwnedDyeOutfit(v[1]) != nil {
			s.RecordActivityEvent(127, req.CharId, 1)
			break
		}
	}
	outfitPreset.Hat = req.Preset.Hat
	outfitPreset.HatDyeSchemeIndex = req.Preset.HatDyeSchemeIndex
	outfitPreset.Hair = req.Preset.Hair
	outfitPreset.HairDyeSchemeIndex = req.Preset.HairDyeSchemeIndex
	outfitPreset.Clothes = req.Preset.Clothes
	outfitPreset.ClothesDyeSchemeIndex = req.Preset.ClothesDyeSchemeIndex
	outfitPreset.Ornament = req.Preset.Ornament
	outfitPreset.OrnamentDyeSchemeIndex = req.Preset.OrnamentDyeSchemeIndex
	outfitPreset.OutfitHideInfo = &model.OutfitHideInfo{
		HideOrn:   req.Preset.OutfitHideInfo.HideOrn,
		HideBraid: req.Preset.OutfitHideInfo.HideBraid,
	}
	outfitPreset.PendTop = req.Preset.PendTop
	outfitPreset.PendTopDyeSchemeIndex = req.Preset.PendTopDyeSchemeIndex
	outfitPreset.PendChest = req.Preset.PendChest
	outfitPreset.PendChestDyeSchemeIndex = req.Preset.PendChestDyeSchemeIndex
	outfitPreset.PendPelvis = req.Preset.PendPelvis
	outfitPreset.PendPelvisDyeSchemeIndex = req.Preset.PendPelvisDyeSchemeIndex
	outfitPreset.PendUpFace = req.Preset.PendUpFace
	outfitPreset.PendUpFaceDyeSchemeIndex = req.Preset.PendUpFaceDyeSchemeIndex
	outfitPreset.PendDownFace = req.Preset.PendDownFace
	outfitPreset.PendDownFaceDyeSchemeIndex = req.Preset.PendDownFaceDyeSchemeIndex
	outfitPreset.PendLeftHand = req.Preset.PendLeftHand
	outfitPreset.PendLeftHandDyeSchemeIndex = req.Preset.PendLeftHandDyeSchemeIndex
	outfitPreset.PendRightHand = req.Preset.PendRightHand
	outfitPreset.PendRightHandDyeSchemeIndex = req.Preset.PendRightHandDyeSchemeIndex
	outfitPreset.PendLeftFoot = req.Preset.PendLeftFoot
	outfitPreset.PendLeftFootDyeSchemeIndex = req.Preset.PendLeftFootDyeSchemeIndex
	outfitPreset.PendRightFoot = req.Preset.PendRightFoot
	outfitPreset.PendRightFootDyeSchemeIndex = req.Preset.PendRightFootDyeSchemeIndex
}

func (g *Game) OutfitPresetSwitch(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OutfitPresetSwitchReq)
	rsp := &proto.OutfitPresetSwitchRsp{
		Status:         proto.StatusCode_StatusCode_Ok,
		CharId:         req.CharId,
		UsePresetIndex: req.UsePresetIndex,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(
			s, proto.SceneActionType_SceneActionType_UpdateFashion, req.CharId)
	}()
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		log.Game.Warnf("保存角色预设装扮失败,角色%v不存在", req.CharId)
		return
	}
	characterInfo.InUseOutfitPresetIndex = req.UsePresetIndex
}

func (g *Game) UpdateCharacterAppearance(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.UpdateCharacterAppearanceReq)
	rsp := &proto.UpdateCharacterAppearanceRsp{
		Status:     proto.StatusCode_StatusCode_Ok,
		CharId:     req.CharId,
		Appearance: nil,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateAppearance, req.CharId)
	}()
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		log.Game.Warnf("保存角色外观失败,角色%v不存在", req.CharId)
		return
	}
	if characterInfo.CharacterAppearance == nil || req.Appearance == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	previousBadge, previousUmbrella := characterInfo.CharacterAppearance.Badge, characterInfo.CharacterAppearance.UmbrellaId
	alg.NoZero(&characterInfo.CharacterAppearance.Badge, req.Appearance.Badge)
	alg.NoZero(&characterInfo.CharacterAppearance.UmbrellaId, req.Appearance.UmbrellaId)
	alg.NoZero(&characterInfo.CharacterAppearance.InsectNetInstanceId, req.Appearance.InsectNetInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.LoggingAxeInstanceId, req.Appearance.LoggingAxeInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.WaterBottleInstanceId, req.Appearance.WaterBottleInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.MiningHammerInstanceId, req.Appearance.MiningHammerInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.CollectionGlovesInstanceId, req.Appearance.CollectionGlovesInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.FishingRodInstanceId, req.Appearance.FishingRodInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.VehicleInstanceId, req.Appearance.VehicleInstanceId)
	alg.NoZero(&characterInfo.CharacterAppearance.ShovelInstanceId, req.Appearance.ShovelInstanceId)

	if previousBadge != characterInfo.CharacterAppearance.Badge && s.GetTeamModel().GetTeamInfo().Char1 == req.CharId {
		s.RecordActivityEvent(143, req.CharId, 1)
	}
	if previousUmbrella != characterInfo.CharacterAppearance.UmbrellaId {
		s.RecordActivityEvent(144, 2, 1)
	}
	rsp.Appearance = characterInfo.GetPbCharacterAppearance()

	// 更新基础信息
	if req.CharId == s.GetTeamModel().GetTeamInfo().Char1 {
		if err := s.UpBasicByTeam(); err != nil {
			log.Game.Errorf("UserId:%v UpBasicByTeam err:%s", s.UserId, err.Error())
		}
	}
}

func (g *Game) CharacterGatherWeaponUpdate(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterGatherWeaponUpdateReq)
	rsp := &proto.CharacterGatherWeaponUpdateRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(
			s, proto.SceneActionType_SceneActionType_UpdateEquip, req.CharacterId)
	}()
	itemInfo := s.GetItemModel().GetItemWeaponInfo(req.WeaponId)
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharacterId)
	if characterInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v 角色:%v 不存在", s.UserId, req.CharacterId)
		return
	}
	if itemInfo != nil {
		characterInfo.GatherWeapon = itemInfo.WeaponId
	} else {
		characterInfo.GatherWeapon = 0
	}
}

func (g *Game) CharacterStarUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterStarUpReq)
	rsp := &proto.CharacterStarUpRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		CharId: req.CharId,
		Star:   0,
		Items:  make([]*proto.ItemDetail, 0),
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateCharacterStar, req.CharId)
	}()
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		log.Game.Warnf("保存角色升星失败,角色%v不存在", req.CharId)
		return
	}
	conf := gdconf.GetCharacterStar(characterInfo.CharacterId, characterInfo.Star+1)
	if conf == nil {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		return
	}
	// 申请事务
	tx, err := s.GetItemModel().Begin()
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_ItemNotEnough
		log.Game.Errorf("玩家:%v申请背包事务失败:%s", s.UserId, err.Error())
		return
	}
	tx.DelBaseItem(uint32(conf.ItemID), int64(conf.ItemNum))
	if tx.Error != nil {
		tx.Rollback()
		rsp.Status = proto.StatusCode_StatusCode_ExploreNumLimit
		log.Game.Errorf("玩家:%v扣除背包物品失败:%s", s.UserId, tx.Error.Error())
		return
	}
	tx.Commit()
	g.send(s, 0, tx.PackNotice)

	characterInfo.Star++
	rsp.Star = characterInfo.Star
}

func (g *Game) CharacterSkillLevelUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterSkillLevelUpReq)
	rsp := &proto.CharacterSkillLevelUpRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		CharId: req.CharId,
		Items:  make([]*proto.ItemDetail, 0),
		Skill:  nil,
	}
	defer g.send(s, msg.PacketId, rsp)
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		log.Game.Warnf("保存角色技能升级失败,角色%v不存在", req.CharId)
		return
	}
	skillInfo, ok := characterInfo.CharacterSkillList[req.SkillId]
	if !ok {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		return
	}
	conf := gdconf.GetSpellLevelUpInfoBySkillId(req.SkillId, skillInfo.SkillLevel)
	if conf == nil {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		return
	}
	// 申请事务
	tx, err := s.GetItemModel().Begin()
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_ItemNotEnough
		log.Game.Errorf("玩家:%v申请背包事务失败:%s", s.UserId, err.Error())
		return
	}

	for _, item := range conf.SpellLevelUpInfoItem {
		for index, itemId := range item.ItemID {
			tx.DelBaseItem(uint32(itemId), int64(item.Num[index]))
			if tx.Error != nil {
				tx.Rollback()
				rsp.Status = proto.StatusCode_StatusCode_ExploreNumLimit
				log.Game.Errorf("玩家:%v扣除背包物品失败:%s", s.UserId, tx.Error.Error())
				return
			}
		}
	}

	tx.Commit()
	g.send(s, 0, tx.PackNotice)

	skillInfo.SkillLevel++
	if char := gdconf.GetCharacterAll(req.CharId); char != nil && char.CharacterInfo != nil {
		for _, id := range char.CharacterInfo.GetSpellIDs() {
			if uint32(id) == req.SkillId {
				s.RecordActivityEvent(157, req.SkillId, 1)
				break
			}
		}
		for _, id := range char.CharacterInfo.GetExSpellIDs() {
			if uint32(id) == req.SkillId {
				s.RecordActivityEvent(158, req.SkillId, 1)
				break
			}
		}
	}
	rsp.Skill = skillInfo.CharacterSkill()
}
