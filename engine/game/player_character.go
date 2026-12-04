package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/constant"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) GetAllCharacterEquip(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.GetAllCharacterEquipRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Items:  make([]*proto.ItemDetail, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) CharacterLevelUp(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterLevelUpReq)
	rsp := &proto.CharacterLevelUpRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		CharId: req.CharId,
		Level:  0,
		Exp:    0,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateCharacterLv, req.CharId)
	}()
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		log.Game.Warnf("保存角色升级失败,角色%v不存在", req.CharId)
		return
	}
	// 申请事务
	tx, err := s.GetItemModel().Begin()
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_ItemNotEnough
		log.Game.Errorf("玩家:%v申请背包事务失败:%s", s.UserId, err.Error())
		return
	}
	// 物品消耗
	itemList := gdconf.GetGlobalConfigConfigure(constant.CharacterLevelUpNeedItem)
	itemExp := uint32(0)
	for index, num := range req.Nums {
		itemId := alg.S2U32(itemList.Values[index])
		if tx.DelBaseItem(itemId, num).Error != nil {
			tx.Rollback()
			rsp.Status = proto.StatusCode_StatusCode_ExploreNumLimit
			log.Game.Errorf("玩家:%v扣除背包物品失败:%s", s.UserId, tx.Error.Error())
			return
		}
		itemExp += constant.ItemAddExp[itemId] * uint32(num)
	}
	level, exp := gdconf.AddCharacterExp(
		gdconf.GetCharacterAll(characterInfo.CharacterId).CharacterInfo.GetGrowthLevelID(),
		int32(characterInfo.Exp+itemExp),
		characterInfo.Level,
		characterInfo.MaxLevel,
	)
	if tx.DelBaseItem(constant.CurrencyGold, int64(itemExp/50)).Error != nil {
		tx.Rollback()
		rsp.Status = proto.StatusCode_StatusCode_ExploreNumLimit
		log.Game.Errorf("玩家:%v扣除金币失败:%s", s.UserId, tx.Error.Error())
		return
	}
	// 给予经验
	characterInfo.Level = level
	characterInfo.Exp = exp

	// 提交事务
	tx.Commit()
	g.send(s, 0, tx.PackNotice)

	rsp.Level = characterInfo.Level
	rsp.Exp = characterInfo.Exp
}

func (g *Game) CharacterLevelBreak(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.CharacterLevelBreakReq)
	rsp := &proto.CharacterLevelBreakRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		CharId:   req.CharId,
		Level:    0,
		Exp:      0,
		MaxLevel: 0,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateCharacterBreakLv, req.CharId)
	}()
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharId)
	if characterInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_CharacterPlaced
		log.Game.Warnf("保存角色升级失败,角色%v不存在", req.CharId)
		return
	}
	conf := gdconf.GetCharacterAll(characterInfo.CharacterId)
	if len(conf.LevelRules) < int(characterInfo.BreakLevel) {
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
	for _, itemInfo := range conf.LevelRules[int(characterInfo.BreakLevel)].RuleNeedItem {
		if tx.DelBaseItem(uint32(itemInfo.NeedItemID), int64(itemInfo.NeedItemCount)).Error != nil {
			tx.Rollback()
			rsp.Status = proto.StatusCode_StatusCode_ExploreNumLimit
			log.Game.Errorf("玩家:%v扣除背包物品失败:%s", s.UserId, tx.Error.Error())
			return
		}
	}
	tx.Commit()
	g.send(s, 0, tx.PackNotice)

	characterInfo.BreakLevel++
	characterInfo.UpMaxLevel()
	rsp.MaxLevel = characterInfo.MaxLevel
	rsp.Level = characterInfo.Level
	rsp.Exp = characterInfo.Exp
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
	outfitPreset := characterInfo.GetOutfitPreset(req.Preset.PresetIndex)
	defer func() {
		rsp.Preset = outfitPreset.OutfitPreset()
	}()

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
	rsp.Skill = skillInfo.CharacterSkill()
}
