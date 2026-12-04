package game

import (
	"errors"
	"gucooing/lolo/db"
	"maps"
	"sync/atomic"
	"time"

	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) SwitchGardenStatus(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.SwitchGardenStatusReq)
	rsp := &proto.SwitchGardenStatusRsp{
		Status:             proto.StatusCode_StatusCode_Ok,
		IsOpen:             false,
		Password:           "",
		PasswordExpireTime: 0,
	}
	defer g.send(s, msg.PacketId, rsp)
	garden := model.GetSceneGardenData(s.UserId, 9999)
	garden.IsOpen = req.IsOpen
	garden.Password = req.Password
	garden.Save()
	rsp.IsOpen = garden.IsOpen
	rsp.Password = garden.Password
	rsp.PasswordExpireTime = garden.PasswordExpireTime
}

func (g *Game) GardenLikeRecord(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.GardenLikeRecordReq)
	rsp := &proto.GardenLikeRecordRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Record: make([]*proto.GardenLikeRecordInfo, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	rows, err := db.GardenLikeRecords(s.UserId)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	for _, row := range rows {
		if basic, ok := db.GetGameBasic(row.UserID); ok {
			rsp.Record = append(rsp.Record, &proto.GardenLikeRecordInfo{PlayerId: row.UserID, Name: basic.NickName, Head: basic.Head, Sign: basic.Sign, LikeNum: row.Count})
		}
	}
}

func (g *Game) DoLikes(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DoLikesReq)
	rsp := &proto.DoLikesRsp{Status: proto.StatusCode_StatusCode_PlayerNotInChannel}
	if prior, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if prior != nil {
			g.send(s, msg.PacketId, prior)
		} else {
			rsp.Status = proto.StatusCode_StatusCode_BadReq
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.CurScene == nil || sp.CurScene.GetSceneId() != 9999 || sp.channelInfo == nil || sp.channelInfo.channelType != model.ChannelTypePrivate || sp.ChannelId < model.PrivateChannelStart {
		return
	}
	if sp.ChannelId == s.UserId || !db.IsUserExists(sp.ChannelId) {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	garden := sp.channelInfo.sceneGardenData
	if garden == nil {
		return
	}
	sp.refreshLikeLimit()
	used, total, err := db.AddGardenLike(s.UserId, sp.ChannelId, model.GardenDay(time.Now()), s.GardenLikeLimit())
	if errors.Is(err, db.ErrGardenLikeLimit) {
		rsp.Status = proto.StatusCode_StatusCode_TipsLikesNumLimit
		return
	}
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	rsp.Status = 1
	rsp.LeftLikeNums = s.GardenLikeLimit() - used
	rsp.LikeNums = garden.LikesNum + total
	s.RememberLifeAction(msg.PacketId, req, rsp)
}

// Channel snapshots read a published numeric quota, never the game loop's
// mutable life-skill map. The spent count itself is read from the database.
func (s *ScenePlayer) refreshLikeLimit() {
	atomic.StoreUint32(&s.likeLimit, s.Player.GardenLikeLimit())
}
func (s *ScenePlayer) snapshotLikesLeft(now time.Time) uint32 {
	limit := atomic.LoadUint32(&s.likeLimit)
	if limit == 0 {
		limit = 10
	}
	used, err := db.GardenLikesUsed(s.UserId, model.GardenDay(now))
	if err != nil || used >= limit {
		return 0
	}
	return limit - used
}

func (g *Game) GardenFurnitureScheme(s *model.Player, msg *alg.GameMsg) {
	g.ensureAutomaticFurniture(s, true)
	rsp := &proto.GardenFurnitureSchemeRsp{
		Status:  proto.StatusCode_StatusCode_Ok,
		Schemes: s.GetGardenModel().Schemes(),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) GardenSchemeFurnitureList(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GardenSchemeFurnitureListReq)
	rsp := &proto.GardenSchemeFurnitureListRsp{
		Status:          proto.StatusCode_StatusCode_Ok,
		SchemeId:        req.SchemeId,
		FurnitureItemId: s.GetGardenModel().GetGardenSchemeInfo(req.SchemeId).FurnitureItemId(),
	}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) GardenFurnitureSave(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GardenFurnitureSaveReq)
	rsp := &proto.GardenFurnitureSaveRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		SchemeId: req.SchemeId,
	}
	defer g.send(s, msg.PacketId, rsp)
	curGarden := model.GetSceneGardenData(s.UserId, 9999)
	if curGarden == nil || curGarden.ReadOnly {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	schema := s.GetGardenModel().GetGardenSchemeInfo(req.SchemeId)
	schema.FurnitureInfoMap = make(map[int64]*model.FurnitureDetailsInfo)

	maps.Copy(schema.FurnitureInfoMap, curGarden.GardenFurnitureInfoMap)
}

func (g *Game) GardenFurnitureRemoveAll(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.GardenFurnitureRemoveAllReq)
	rsp := &proto.GardenFurnitureRemoveAllRsp{
		Status: proto.StatusCode_StatusCode_Ok,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	scenePlayer.channelInfo.dispatchGarden(&rsp.Status, &SceneGardenFurnitureCtx{
		FurnitureInfos: make([]*proto.FurnitureDetailsInfo, 0),
		AllUpdate:      true,
		ScenePlayer:    scenePlayer,
	})
}

func (g *Game) GardenFurnitureSchemeSetName(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GardenFurnitureSchemeSetNameReq)
	rsp := &proto.GardenFurnitureSchemeSetNameRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		SchemeId: req.SchemeId,
		Name:     "",
	}
	defer g.send(s, msg.PacketId, rsp)
	schema := s.GetGardenModel().GetGardenSchemeInfo(req.SchemeId)
	schema.SchemeName = req.Name
	rsp.Name = schema.SchemeName
}

func (g *Game) GardenFurnitureApplyScheme(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GardenFurnitureApplySchemeReq)
	rsp := &proto.GardenFurnitureApplySchemeRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		SchemeId: req.SchemeId,
	}
	defer g.send(s, msg.PacketId, rsp)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if scenePlayer == nil ||
		scenePlayer.channelInfo == nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotInChannel
		log.Game.Warnf("玩家:%v没有加入房间", s.UserId)
		return
	}
	schema := s.GetGardenModel().GetGardenSchemeInfo(req.SchemeId)
	scenePlayer.channelInfo.dispatchGarden(&rsp.Status, &SceneGardenFurnitureCtx{
		FurnitureInfos: schema.FurnitureDetailsInfos(),
		AllUpdate:      true,
		ScenePlayer:    scenePlayer,
	})
}

func (g *Game) GardenPlaceCharacter(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GardenPlaceCharacterReq)
	rsp := &proto.GardenPlaceCharacterRsp{
		Status:      proto.StatusCode_StatusCode_Ok,
		CharacterId: req.CharacterId,
		FurnitureId: req.FurnitureId,
		SeatId:      req.SeatId,
		IsRemove:    req.IsRemove,
	}
	defer g.send(s, msg.PacketId, rsp)
	characterInfo := s.GetCharacterModel().GetCharacterInfo(req.CharacterId)
	scenePlayer := g.getWordInfo().getScenePlayer(s)
	if characterInfo == nil || scenePlayer == nil ||
		scenePlayer.channelInfo == nil ||
		scenePlayer.channelInfo.ChannelId != s.UserId {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	channel := scenePlayer.channelInfo
	garden := channel.sceneGardenData
	if channel.channelType != model.ChannelTypePrivate || garden == nil || garden.ReadOnly {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	rsp.Status = s.EditHome(garden, func(staged *model.SceneGardenData, p *model.Player) proto.StatusCode {
		if req.IsRemove {
			if !staged.RemovePlacedCharacter(req.CharacterId) {
				return proto.StatusCode_StatusCode_BadReq
			}
		} else {
			if req.FurnitureId != 0 {
				if staged.GardenFurnitureInfoMap[req.FurnitureId] == nil || !channel.seatAvailable(0, req.FurnitureId, req.SeatId) {
					return proto.StatusCode_StatusCode_BadReq
				}
			}
			if !staged.AddPlacedCharacter(&proto.ScenePlacedCharacter{CharacterId: req.CharacterId, FurnitureId: req.FurnitureId, SeatId: req.SeatId, OutfitPreset: scenePlayer.CurScene.GetScenePlayerInfo().GetPbSceneCharacterOutfitPreset(characterInfo)}) {
				return proto.StatusCode_StatusCode_BadReq
			}
		}
		p.GetCharacterModel().SetPlacedCharacter(req.CharacterId, req.IsRemove)
		return 1
	})
	if rsp.Status != 1 {
		return
	}
	scenePlayer.channelInfo.dispatchGarden(&rsp.Status, &SceneGardenFurnitureCtx{
		Remove:      req.IsRemove,
		CharacterId: req.CharacterId,
	})
}
