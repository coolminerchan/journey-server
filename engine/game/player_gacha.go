package game

import (
	"fmt"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) GachaList(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.GachaListRsp{
		Status: proto.StatusCode_StatusCode_Ok,
		Gachas: make([]*proto.GachaInfo, 0),
	}
	defer g.send(s, msg.PacketId, rsp)
	for _, v := range gdconf.GetOpenGachas() {
		rsp.Gachas = append(rsp.Gachas, s.GachaDisplay(uint32(v.Conf.ID)))
	}
}

func (g *Game) GachaRecord(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GachaRecordReq)
	rsp := &proto.GachaRecordRsp{
		Status:    proto.StatusCode_StatusCode_Ok,
		GachaId:   req.GachaId,
		Page:      req.Page, // 当前页
		TotalPage: 0,        // 总页
		Records:   nil,
	}
	defer g.send(s, msg.PacketId, rsp)
	if req.Page == 0 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	list, pages, err := db.GachaHistoryPage(s.UserId, req.Page, gdconf.GachaHistoryIDs(req.GachaId), s.CapturedGachaRecords(req.GachaId))
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	rsp.Records = list
	rsp.TotalPage = pages

}

func (g *Game) Gacha(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GachaReq)
	rsp := &proto.GachaRsp{
		Status: proto.StatusCode_StatusCode_GachaErr,
		Items:  nil,
		Info:   nil,
	}
	defer func() {
		if rsp.Info == nil && gdconf.GetGachaData(req.GachaId) != nil {
			rsp.Info = s.GachaDisplay(req.GachaId)
		}
		g.send(s, msg.PacketId, rsp)
	}()
	if msg.PacketId != 0 {
		if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
			if v, ok := cached.(*proto.GachaRsp); ok {
				*rsp = *v
			} else {
				rsp.Status = proto.StatusCode_StatusCode_BadReq
			}
			return
		}
	}
	ctx, err := s.NewGachaCtx(req)
	if err != nil {
		rsp.Status = model.GachaErrorStatus(err)
		log.Game.Errorf("NewGachaCtx err:%v", err)
		return
	}
	questChanged := map[uint32]bool{}
	var questItems []*proto.ItemDetail
	if err = ctx.RunWithProgress(func(p *model.Player) proto.StatusCode {
		_, items, status := applyQuestEvent(p, questEvent{Kind: 38, Param: req.GachaId, Amount: 1, Key: fmt.Sprintf("gacha/%s/%d", s.LoginUUID, msg.EnsureIngressID())}, questChanged)
		questItems = items
		return status
	}); err != nil {
		rsp.Status = model.GachaErrorStatus(err)
		log.Game.Errorf("Gacha run failed: %v", err)
		return
	}
	rsp.Status = proto.StatusCode_StatusCode_Ok
	rsp.Items = ctx.ItemDetails
	rsp.Info = s.GachaDisplay(req.GachaId)
	if msg.PacketId != 0 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	s.RecordActivityEvent(38, req.GachaId, uint64(len(ctx.ItemDetails)))
	g.send(s, 0, ctx.ItemTx.PackNotice)
	g.questNotice(s, questChanged, questItems)
}

func (g *Game) OptionalUpPoolItem(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OptionalUpPoolItemReq)
	rsp := &proto.OptionalUpPoolItemRsp{
		Status: proto.StatusCode_StatusCode_GachaItemNotExist,
		Info:   nil,
	}
	if req.GachaId == 4000 {
		g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			cfg := gdconf.GetGachaData(4000)
			if cfg == nil {
				return nil, nil, proto.StatusCode_StatusCode_GachaItemNotExist
			}
			group := uint32(0)
			if req.ItemId != 0 {
				for poolID, pool := range cfg.Pools {
					if req.PooId != 0 && uint32(poolID) != req.PooId {
						continue
					}
					for _, item := range pool.GetItems() {
						if item != nil && item.IsOptional && uint32(item.ItemID) == req.ItemId {
							if group != 0 && group != uint32(poolID) {
								return nil, nil, proto.StatusCode_StatusCode_GachaItemNotExist
							}
							group = uint32(poolID)
						}
					}
				}
				if group == 0 {
					return nil, nil, proto.StatusCode_StatusCode_GachaItemNotExist
				}
			}
			return s.QuestRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
				row := staged.GetGachaModel().GetGachaInfo(4000)
				if row.OptionalItemId != req.ItemId || req.ItemId == 0 {
					row.WishMisses = new(uint32)
				}
				row.OptionalItemId = req.ItemId
				row.ChoosePoolId = group
				row.WishEdited = true
				return nil, nil, 1
			})
		}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
			rsp.Status = status
			if status == 1 {
				rsp.Info = s.GachaDisplay(4000)
			}
		})
		return
	}
	defer g.send(s, msg.PacketId, rsp)
	conf := gdconf.GetGachaData(req.GachaId)
	if conf == nil || !conf.AllowsWish(req.ItemId) {
		return
	}
	info := s.GetGachaModel().GetGachaInfo(req.GachaId)
	info.OptionalItemId = req.ItemId
	rsp.Info = info.GachaInfo()
	rsp.Status = proto.StatusCode_StatusCode_Ok
}

func (g *Game) ChooseGacha(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ChooseGachaReq)
	rsp := &proto.ChooseGachaRsp{
		Status:          proto.StatusCode_StatusCode_GachaOptional,
		ChooseGachaPool: 0,
		GachaId:         req.GachaId,
	}
	defer g.send(s, msg.PacketId, rsp)
	conf := gdconf.GetGachaData(req.GachaId)
	chosen := gdconf.GetGachaData(req.ChooseGachaPool)
	if conf == nil || !conf.AllowsChoice(req.ChooseGachaPool) || chosen == nil || chosen.IsOptional() {
		return
	}
	info := s.GetGachaModel().GetGachaInfo(req.GachaId)
	info.ChoosePoolId = req.ChooseGachaPool

	rsp.ChooseGachaPool = info.ChoosePoolId
	rsp.Status = proto.StatusCode_StatusCode_Ok
}

func (g *Game) GachaFullPick(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GachaFullPickReq)
	rsp := &proto.GachaFullPickRsp{}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		cfg := gdconf.GetGachaData(req.GachaId)
		if req.GachaId != 2000 || cfg == nil || cfg.Conf.OptionalNum <= 0 || cfg.WishPool == nil {
			return nil, nil, proto.StatusCode_StatusCode_GachaFullPickNotExist
		}
		allowed := false
		for _, item := range cfg.WishPool.Items {
			if item != nil && req.ItemId != 0 && uint32(item.ItemID) == req.ItemId {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, nil, proto.StatusCode_StatusCode_GachaItemNotExist
		}
		return s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			row := p.GetGachaModel().GetGachaInfo(req.GachaId)
			if row.GachaInfo().HasFullPick {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			if row.GachaTimes < uint32(cfg.Conf.OptionalNum) {
				return nil, nil, proto.StatusCode_StatusCode_GachaFullPickNotExist
			}
			return p.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: req.ItemId, ItemNum: 1}}, func(staged *model.Player) proto.StatusCode {
				staged.GetGachaModel().GetGachaInfo(req.GachaId).FullPickClaimed = true
				return proto.StatusCode_StatusCode_Ok
			})
		})
	}, func(items []*proto.ItemDetail, status proto.StatusCode) { rsp.Item = items; rsp.Status = status })
}
