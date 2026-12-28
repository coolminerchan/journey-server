package game

import (
	"strconv"
	"time"

	"github.com/bytedance/sonic"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/pkg/ofnet"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) PlayerLogin(conn ofnet.Conn, userId uint32, uuid string, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlayerLoginReq)
	rsp := &proto.PlayerLoginRsp{
		Status:           proto.StatusCode_StatusCode_Ok,
		IsReconnect:      req.IsReconnect,
		ReconnectSuccess: req.IsReconnect, // 重新连接是否成功
	}
	// 重复登录检查
	s := g.GetUser(userId)
	if req.IsReconnect { // 是否重新连接 无玩家缓存时拒绝重新连接
		rsp.IsReconnect = s != nil
		rsp.ReconnectSuccess = s != nil

		if !rsp.IsReconnect {
			conn.Send(msg.PacketId, rsp)
			return
		}
	}
	if s != nil {
		if s.LoginUUID == uuid { // uuid相同代表同一连接，直接跳出初始化
			goto login
		}
		g.offlinePlayer(s,
			proto.PlayerOfflineReason_PlayerOfflineReason_AnotherLogin) // 下线老玩家
	} else {
		// 新登录 判断是否满人了

		// 拉取数据
		dbUser, err := db.GetOFGameByUserId(userId)
		if err != nil {
			rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
			log.Game.Warnf("数据库拉取玩家:%v数据失败:%s", userId, err.Error())
			conn.Send(msg.PacketId, rsp)
			return
		}
		basic, err := db.GetGameBasicOrCreate(userId)
		if err != nil {
			log.Game.Warnf("UserId:%v 登录失败,获取玩家基础数据失败:%s", userId, err.Error())
			rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
			conn.Send(msg.PacketId, rsp)
			return
		}
		s = &model.Player{
			UserId:   userId,
			NickName: basic.NickName,
			Created:  basic.CreatedAt,
		}
		if len(dbUser.BinData) != 0 {
			if err := sonic.Unmarshal(dbUser.BinData, s); err != nil {
				rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
				log.Game.Warnf("玩家:%v数据序列化失败:%s", userId, err.Error())
				conn.Send(msg.PacketId, rsp)
				return
			}
		} else {
			// newPlayer
			characterInfo := s.AddCharacter(101001)
			if characterInfo == nil {
				log.Game.Errorf("初始化默认角色:%v失败", 101001)
			}
			for _, characterId := range gdconf.GetConstant().DefaultCharacter {
				s.AddCharacter(characterId)
			}
			s.GetItemModel().InitItem()
			s.SupplyStarterMaterials()
		}
		s.VitalityLegacyAnchor = dbUser.UpdatedAt.Unix()
		if code := s.RepairHomeResidents(); code != 1 {
			rsp.Status = code
			conn.Send(msg.PacketId, rsp)
			return
		}
		g.userMap[userId] = s
	}
login:
	s.Init(conn, uuid)
	s.SetFurnitureRetailResource(req.GetResourceVersion())
	s.SetHistoryRetailResource(req.GetClientVersion(), req.GetResourceVersion())

	basic, err := db.GetGameBasicOrCreate(userId)
	if err != nil {
		log.Game.Warnf("UserId:%v 登录失败,获取玩家基础数据失败:%s", s.UserId, err.Error())
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		conn.Send(msg.PacketId, rsp)
		return
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.IsReconnect {
			g.loginGame(s)
		}
	}()
	// The login inventory snapshot below includes a successfully committed home grant.
	g.ensureAutomaticFurniture(s, false)
	// s.AllItemModel()
	// pack
	{
		rsp.ClientSeqId = msg.SeqId
		rsp.ServerSeqId = s.GetSeqId()
	}
	// 基础信息
	{
		rsp.PlayerName = basic.NickName
		rsp.RegisterTime = uint32(s.Created.Unix())
		rsp.AnalysisAccountId = strconv.Itoa(int(s.UserId))
	}
	// 加入房间
	scenePlayer := g.getWordInfo().addScenePlayer(s)
	if scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_SceneChannelNotExist
		return
	}
	// 场景
	{
		rsp.SceneId = scenePlayer.CurScene.GetSceneId()
		rsp.ChannelId = scenePlayer.ChannelId
	}
	// 其他信息
	{
		rsp.ServerTimeMs = time.Now().UnixMilli()
		rsp.RegionName = "cn_prod_main"
		rsp.PlayerAgeRange = 0
		rsp.Tags = 0
		rsp.ServerTimeZone = 28800
		rsp.ClientLogServerToken = "114514"
	}
	s.JourneyPlatform = journeyPlatform(req.OsVer)
	log.Game.Infof("UserId:%v Name:%s IP:%s 设备:%s 系统:%s 登录成功!",
		s.UserId, rsp.PlayerName, req.Ip, req.DeviceModel, req.OsVer)
}

func (g *Game) PlayerMainData(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.PlayerMainDataRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		if rsp.Status == proto.StatusCode_StatusCode_Ok {
			g.loginGame(s)
		}
	}()
	if code := journeyRecoverStoryLogin(s); code != 1 {
		rsp.Status = code
		return
	}
	if code := journeyRestoreJumpReceipt(s); code != 1 {
		rsp.Status = code
		return
	}
	if code := g.ensureVitalityRecovery(s, time.Now(), false); code != 1 {
		rsp.Status = code
		return
	}
	if code := g.ensureDailyQuestActivation(s, time.Now(), false); code != 1 {
		rsp.Status = code
		return
	}
	if code := g.ensureRandomTaskActivation(s, time.Now(), false); code != 1 {
		rsp.Status = code
		return
	}
	if code := g.ensureMapDailyActivation(s, 0, time.Now(), false); code != 1 {
		rsp.Status = code
		return
	}
	// 基础信息
	{
		basic, ok := db.GetGameBasic(s.UserId)
		if !ok {
			log.Game.Warnf("UserId:%v 登录失败,获取玩家基础数据失败 玩家不存在", s.UserId)
			rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
			return
		}
		rsp.PlayerId = s.UserId
		rsp.PlayerLabel = s.PlayerLabel()
		if s.Wardrobe != nil {
			rsp.TotalGuaranteeDyeNum = s.Wardrobe.Misses
			rsp.UnSaveOutfitDyeScheme = s.Wardrobe.Pending
		}
		rsp.PlayerName = basic.NickName
		rsp.Level = basic.Level
		rsp.Sign = basic.Sign
		rsp.Exp = basic.Exp
		rsp.Level, rsp.Exp = s.NormalizeLevelCap(basic.Level, basic.Exp)
		rsp.Head = model.DisplayHead(basic.Head)
		rsp.CreateTime = uint32(s.Created.Unix())
		rsp.Birthday = basic.Birthday
		rsp.IsHideBirthday = basic.IsHideBirthday
		rsp.PhoneBackground = basic.PhoneBackground
		rsp.Appearance = model.GetPlayerAppearance(s.UserId)
		rsp.WorldLevel = s.GetSceneModel().GetWorldLevel()
		if gdconf.GetGameplayRules().VirtualMonthCardEnabled && s.MonthCard != nil {
			rsp.MonthCardOverDueTime = s.MonthCard.Expires
			rsp.MonthCardRewardDays = s.MonthCard.ClaimedDays
		}
		rsp.PetInstanceId = s.GetSceneModel().CurPetInstanceId
	}
	// 已获得的角色
	{
		s.SelectOwnedLifeTools()
		rsp.Characters = s.GetCharacterModel().GetAllPbCharacter()
	}
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil {
		rsp.Status = proto.StatusCode_StatusCode_SceneChannelIsFull
		return
	}
	// 场景
	{
		rsp.ChannelId = scenePlayer.ChannelId
		rsp.ChannelLabel = g.channelLabel(scenePlayer.CurScene.GetSceneId(), scenePlayer.ChannelId)
		rsp.SceneId = scenePlayer.CurScene.GetSceneId()
	}
	// 队伍
	{
		rsp.Team = s.GetTeamModel().GetTeamInfo().Team()
	}
	// buff
	{
		rsp.PlayerBuffs = s.PlayerFoodBuffs(time.Now())
	}
	// 其他
	{
		rsp.PlayerDropRateInfo = s.GetPbPlayerDropRateInfo()
		rsp.QuestDetail = s.GetQuestDetail()
		rsp.QuestionnaireInfo = s.GetPlayerQuestionnaireInfo()
		rsp.UnlockFunctions = s.GetUnlockFunctions()
		rsp.PlacedCharacters = s.GetCharacterModel().GetPlacedCharacters() // 摆放的角色列表
		rsp.FurnitureItemInfo = s.GetItemModel().FurnitureItemInfo()       // 已摆放的家具
		rsp.DailyTask = s.RandomTaskMainAt(time.Now())
	}
}

func (g *Game) loginGame(s *model.Player) {
	// Seed the profession counters before the first crafting page asks for its full snapshot.
	if s.Progress != nil {
		for kind := proto.LifeType_LifeType_Cooking; kind <= proto.LifeType_LifeType_Gathering; kind++ {
			base := s.Progress.Life[uint32(kind)].GetLifeBaseInfo()
			if base != nil && base.LifeType == kind {
				g.send(s, 0, &proto.LifeProficiencyNotice{Status: 1, LifeProficiency: &proto.LifeProficiency{LifeType: kind, ProficiencyValue: base.ProficiencyValue}})
			}
		}
	}
	g.send(s, 0, &proto.IntimacyGiftDayCountNotice{Status: 1, Count: s.IntimacyGiftsToday(time.Now())})
	g.send(s, 0, &proto.PetWarehouseLimitNotice{Status: 1, WarehouseLimit: petCapacity(s)})
	now := time.Now()
	if gdconf.GetGameplayRules().VirtualMonthCardEnabled && s.MonthCard != nil && s.MonthCard.Expires > now.Unix() {
		g.send(s, 0, &proto.MonthCardNotice{Status: 1, OverDueTime: s.MonthCard.Expires, IsRewardToday: s.MonthCard.ClaimedToday(now)})
	}
	g.dailyQuestNotice(s, time.Now(), true)
	g.randomTaskNotice(s, time.Now(), true)
	if err := g.ensureDailyMail(s, time.Now()); err != nil {
		log.Game.Errorf("玩家%v当天测试邮件暂未发送：%v", s.UserId, err)
	}
	g.ensureWelcomeBadgeMail(s, now)
	g.send(s, 0, s.ActionUnlockNotice())
	// 资源点采集
	g.GatherSceneLimitRecoveryNotice(s)
	// 物品
	g.AllPackNotice(s)
	// 祝福树
	g.BlessTreeNotice(s)
	g.trackReferral(s, time.Now(), true)
	g.activityLogin(s)
	// 进入房间
	g.getWordInfo().joinSceneChannel(s)
	g.mpLogin(s)
	// Re-evaluate only already accepted ordinary objectives from real current
	// holdings/area/source ratios; entrance policy is not a completion fact.
	g.questPositiveEvent(s, questEvent{Scene: g.worldHistoryScene(s)})
	// 初始化聊天
	g.chatInit(s)
	g.send(s, 0, &proto.GmNotice{
		Status: proto.StatusCode_StatusCode_Ok,
		Notice: alg.GmNotice,
	})
}

// Explicit client logout uses the same room cleanup as a closed connection.
func (g *Game) PlayerOffline(s *model.Player, msg *alg.GameMsg) {
	g.send(s, msg.PacketId, &proto.PlayerOfflineRsp{Status: proto.StatusCode_StatusCode_Ok, Reason: proto.PlayerOfflineReason_PlayerOfflineReason_Logout})
	g.offlinePlayer(s, proto.PlayerOfflineReason_PlayerOfflineReason_None)
}

func (g *Game) PlayerPing(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PlayerPingReq)
	rsp := &proto.PlayerPingRsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		ClientTimeMs: req.ClientTimeMs,
		ServerTimeMs: time.Now().UnixMilli(),
	}
	g.send(s, msg.PacketId, rsp)
	g.advanceLoginInventory(s, false, time.Now())
}

func (g *Game) ChangeNickName(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeNickNameReq)
	rsp := &proto.ChangeNickNameRsp{
		Status:          proto.StatusCode_StatusCode_Ok,
		NickName:        "",
		Items:           make([]*proto.ItemDetail, 0),
		RenameAllowTime: 0,
	}
	defer func() {
		g.send(s, msg.PacketId, rsp)
		g.SceneActionCharacterUpdate(s, proto.SceneActionType_SceneActionType_UpdateNickname)
	}()
	err := db.UpGameBasic(s.UserId, func(basic *db.OFGameBasic) bool {
		basic.NickName = req.NickName
		basic.Birthday = req.Birthday
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		log.Game.Errorf("UserId:%v 修改基础信息失败:%s", s.UserId, err.Error())
		return
	}
	s.NickName = req.NickName
	rsp.NickName = s.NickName
}

func (g *Game) UnlockHeadList(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.UnlockHeadListReq)
	rsp := &proto.UnlockHeadListRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Heads:  unlockedPortraits(s),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) UpdatePlayerAppearance(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.UpdatePlayerAppearanceReq)
	rsp := &proto.UpdatePlayerAppearanceRsp{
		Status:     proto.StatusCode_StatusCode_Ok,
		Appearance: nil,
	}
	defer func() {
		rsp.Appearance = model.GetPlayerAppearance(s.UserId)
		g.send(s, msg.PacketId, rsp)
	}()
	err := db.UpGameBasic(s.UserId, func(basic *db.OFGameBasic) bool {
		basic.Pendant = req.Appearance.Pendant
		basic.AvatarFrame = req.Appearance.AvatarFrame
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		log.Game.Errorf("UserId:%v func db.UpGameBasic err:%v", s.UserId, err)
	}
}

func (g *Game) ChangePhoneBackground(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangePhoneBackgroundReq)
	rsp := &proto.ChangePhoneBackgroundRsp{
		Status:          proto.StatusCode_StatusCode_Ok,
		PhoneBackground: req.PhoneBackground,
	}
	defer g.send(s, msg.PacketId, rsp)
	var changedBackground bool
	err := db.UpGameBasic(s.UserId, func(basic *db.OFGameBasic) bool {
		changedBackground = basic.PhoneBackground != req.PhoneBackground
		basic.PhoneBackground = req.PhoneBackground
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		log.Game.Errorf("UserId:%v func db.UpGameBasic err:%v", s.UserId, err)
	} else if changedBackground {
		s.RecordActivityEvent(143, 0, 1)
	}
}

func (g *Game) ChangeIsHideBirthday(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.ChangeIsHideBirthdayReq)
	rsp := &proto.ChangeIsHideBirthdayRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	err := db.UpGameBasic(s.UserId, func(basic *db.OFGameBasic) bool {
		basic.IsHideBirthday = !basic.IsHideBirthday
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		log.Game.Errorf("UserId:%v func db.UpGameBasic err:%v", s.UserId, err)
	}
}

func (g *Game) ChangeHideType(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeHideTypeReq)
	rsp := &proto.ChangeHideTypeRsp{
		Status:    proto.StatusCode_StatusCode_Ok,
		HideValue: 0,
	}
	defer g.send(s, msg.PacketId, rsp)
	err := db.UpGameBasic(s.UserId, func(basic *db.OFGameBasic) bool {
		if basic.HideValue&uint32(req.HideType) != 0 {
			basic.HideValue &^= uint32(req.HideType)
		} else {
			basic.HideValue |= uint32(req.HideType)
		}
		rsp.HideValue = basic.HideValue
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		log.Game.Errorf("UserId:%v func db.UpGameBasic err:%v", s.UserId, err)
	}
}

func (g *Game) ChangeSign(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChangeSignReq)
	rsp := &proto.ChangeSignRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Sign:   req.Sign,
	}
	defer g.send(s, msg.PacketId, rsp)
	err := db.UpGameBasic(s.UserId, func(basic *db.OFGameBasic) bool {
		basic.Sign = req.Sign
		return true
	})
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		log.Game.Errorf("UserId:%v func db.UpGameBasic err:%v", s.UserId, err)
	}
}

func (g *Game) GamePlayReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GamePlayRewardReq)
	rsp := &proto.GamePlayRewardRsp{Status: proto.StatusCode_StatusCode_ModuleClose}
	defer g.send(s, msg.PacketId, rsp)
	if req.RewardId != 1003 {
		return
	}
	if req.Num != 1 || g.worldHistoryScene(s) != 9999 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	rsp.Items, rsp.Status = g.grantPrologue(s)
}

func (g *Game) GetAchieveOneGroup(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetAchieveOneGroupReq)
	rsp := &proto.GetAchieveOneGroupRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		CurrentGroupAchieveInfo: &proto.OneGroupAchieveInfo{
			GroupId:              0,
			RewardedAchieveIdLst: make([]uint32, 0),
			AchieveLst:           make([]*proto.Achieve, 0),
			FinishAchieveLst:     make([]*proto.FinishAchieveInfo, 0),
		},
		IsReward: false,
	}
	defer g.send(s, msg.PacketId, rsp)
	if c := gdconf.GetProgressionCatalog(); c == nil || c.Groups[req.GroupId] == nil {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	rsp.CurrentGroupAchieveInfo = s.AchievementGroup(req.GroupId)
	for _, id := range s.GameplayState().RewardedGroups {
		if id == req.GroupId {
			rsp.IsReward = true
		}
	}
}

func (g *Game) GetAchieveGroupList(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.GetAchieveGroupListReq)
	rsp := &proto.GetAchieveGroupListRsp{
		Status:             proto.StatusCode_StatusCode_Ok,
		RewardedGroupIdLst: make([]uint32, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	rsp.RewardedGroupIdLst = append([]uint32{}, s.GameplayState().RewardedGroups...)
}

func (g *Game) GenericGameA(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GenericGameAReq)
	rsp := &proto.GenericGameARsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		GenericMsgId: req.GenericMsgId,
		Params:       make([]*proto.CommonParam, 0),
	}
	if req.GenericMsgId == uint32(proto.GenericMsgId_GenericMsgId_ResetDyeParameter) {
		g.resetDyePalette(s, msg, req)
		return
	}
	if req.GenericMsgId == uint32(proto.GenericMsgId_GenericMsgId_PaymentAddDyeScheme) {
		g.buyDyeScheme(s, msg, req)
		return
	}
	if req.GenericMsgId == uint32(proto.GenericMsgId_GenericMsgId_DungeonMulti) {
		rsp.Params, rsp.Status = dungeonMultiple(s, req.Params, req.ParamMap)
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) GenericGameB(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GenericGameBReq)
	rsp := &proto.GenericGameBRsp{
		Status:       proto.StatusCode_StatusCode_Ok,
		GenericMsgId: req.GenericMsgId,
		Params:       make([]*proto.CommonParam, 0),
	}
	if req.GenericMsgId == uint32(proto.GenericMsgId_GenericMsgId_DungeonMulti) {
		rsp.Params, rsp.Status = dungeonMultiple(s, req.Params, req.ParamMap)
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) PlayerVitality(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.PlayerVitalityReq)
	rsp := &proto.PlayerVitalityRsp{
		Status:         proto.StatusCode_StatusCode_Ok,
		VitalityBuyNum: 0,
		Items:          []*proto.ItemDetail{resourceItem(s, 10)},
	}
	defer g.send(s, msg.PacketId, rsp)
	if code := g.ensureVitalityRecovery(s, time.Now(), false); code != 1 {
		rsp.Status = code
		rsp.Items = nil
		return
	}
	rsp.Items = []*proto.ItemDetail{resourceItem(s, 10)}
}
