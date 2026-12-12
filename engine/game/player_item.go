package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"sort"
)

func ensureTreasureInventory(s *model.Player) ([]*proto.ItemDetail, bool) {
	if !s.NeedsTreasureMaps() {
		return nil, true
	}
	_, delta, code := s.WorldRewardSnapshot(func(next *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		items, status := next.PrepareTreasureMaps()
		return nil, items, status
	})
	return delta, code == 1
}

// Treasure maps are inventory instances. Existing stack-format saves are
// converted on demand, and the unconverted remainder is retained on disk.
func projectTreasureItems(s *model.Player, items []*proto.ItemDetail) []*proto.ItemDetail {
	for _, v := range items {
		m := v.GetMainItem()
		if m.GetItemTag() != proto.EBagItemTag_EBagItemTag_TreasureMap || m.GetBaseItem() == nil || v.PackType != proto.PackType_PackType_Inventory {
			continue
		}
		added, ok := ensureTreasureInventory(s)
		if !ok {
			return items
		}
		out := make([]*proto.ItemDetail, 0, len(items)+len(added))
		for _, row := range items {
			info := row.GetMainItem()
			if row.GetPackType() == proto.PackType_PackType_Inventory && info.GetItemTag() == proto.EBagItemTag_EBagItemTag_TreasureMap && info.GetBaseItem() != nil {
				continue
			}
			out = append(out, row)
		}
		return append(out, added...)
	}
	return items
}
func (g *Game) AllPackNotice(s *model.Player) {
	if missing := s.MissingWardrobeEvidence(); len(missing) != 0 {
		_, _, status := s.QuestRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			shadow.RestoreWardrobeEvidence(missing)
			return nil, nil, proto.StatusCode_StatusCode_Ok
		})
		if status != proto.StatusCode_StatusCode_Ok {
			log.Game.Warnf("玩家 %d 的服饰记录未能恢复，将在下次登录重试", s.UserId)
		}
	}
	g.recoverCityWorldTemp(s)
	if changed, status := s.ReconcileLifeStatRewards(); status == 1 && len(changed) > 0 {
		s.SetActiveTime()
		s.SavePlayer()
	}
	_, treasureReady := ensureTreasureInventory(s)
	itemModel := s.GetItemModel()
	baseMap := itemModel.GetItemBaseMap()
	fashionMap := itemModel.GetItemFashionMap()
	weaponMap := itemModel.GetItemWeaponMap()
	armorMap := itemModel.GetItemArmorMap()
	posterMap := itemModel.GetItemPosterMap()
	equipped := loginEquipped(s)
	inscriptionMap := itemModel.GetItemInscriptionMap()
	petMap := itemModel.GetItemPetInfoMap()

	notice := &proto.PackNotice{
		Status:          proto.StatusCode_StatusCode_Ok,
		Items:           make([]*proto.ItemDetail, 0, len(baseMap)+len(fashionMap)+len(weaponMap)+len(armorMap)+len(posterMap)+len(inscriptionMap)+len(petMap)),
		TempPackMaxSize: 30,
		IsClearTempPack: true,
	}
	notice.Items = append(notice.Items, s.TreasureInventory()...)
	for _, v := range baseMap {
		if v == nil || (treasureReady && v.ItemType == proto.EBagItemTag_EBagItemTag_TreasureMap) {
			continue
		}
		notice.Items = append(notice.Items, v.ItemDetail())
	}
	for _, v := range fashionMap {
		notice.Items = append(notice.Items, v.ItemDetail())
	}
	for _, v := range weaponMap {
		notice.Items = append(notice.Items, v.ItemDetail())
	}
	for _, v := range armorMap {
		notice.Items = append(notice.Items, v.ItemDetail())
	}
	// The client reads the poster catalogue via GetPoster. Sending unassigned
	// instances as bag changes also runs the character red-dot scan for them.
	for _, v := range posterMap {
		if v != nil && (v.WearerId != 0 || equipped[loginItemKey{loginPoster, v.InstanceId}]) {
			notice.Items = append(notice.Items, v.ItemDetail())
		}
	}
	for _, v := range inscriptionMap {
		notice.Items = append(notice.Items, v.ItemDetail())
	}
	for _, v := range petMap {
		notice.Items = append(notice.Items, v.ItemDetail())
	}
	for _, item := range s.PendingTempPack().ItemInfos {
		notice.Items = append(notice.Items, &proto.ItemDetail{MainItem: item, PackType: proto.PackType_PackType_TempPack})
	}
	g.prepareLoginInventory(s, notice, equipped)
	g.send(s, 0, notice)
}

func (g *Game) PackNoticeByItems(s *model.Player, items []*proto.ItemDetail) {
	items = projectTreasureItems(s, items)
	g.send(s, 0, &proto.PackNotice{
		Status:          proto.StatusCode_StatusCode_Ok,
		Items:           items,
		TempPackMaxSize: 0,
		IsClearTempPack: false,
	})
	g.notifyAbilityUnlocks(s, items)
}

func (g *Game) GetWeapon(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetWeaponReq)
	weaponMap := s.GetItemModel().GetItemWeaponMap()
	rsp := &proto.GetWeaponRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		Weapons:  make([]*proto.WeaponInstance, 0, len(weaponMap)),
		TotalNum: uint32(len(weaponMap)),
		EndIndex: uint32(len(weaponMap)),
	}
	defer g.send(s, msg.PacketId, rsp)
	for _, v := range weaponMap {
		if req.WeaponSystemType == proto.EWeaponSystemType_EWeaponSystemType_None ||
			req.WeaponSystemType == v.WeaponSystemType {
			rsp.Weapons = append(rsp.Weapons, v.WeaponInstance())
		}
	}
}

func (g *Game) GetArmor(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetArmorReq)
	armorMap := s.GetItemModel().GetItemArmorMap()
	rsp := &proto.GetArmorRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		Armors:   make([]*proto.ArmorInstance, 0, len(armorMap)),
		TotalNum: uint32(len(armorMap)),
		EndIndex: uint32(len(armorMap)),
	}
	defer g.send(s, msg.PacketId, rsp)
	for _, v := range armorMap {
		if req.WeaponSystemType == proto.EWeaponSystemType_EWeaponSystemType_None ||
			req.WeaponSystemType == v.WeaponSystemType {
			rsp.Armors = append(rsp.Armors, v.ArmorInstance())
		}
	}
}

func (g *Game) GetPoster(s *model.Player, msg *alg.GameMsg) {
	// req := msg.Body.(*proto.GetPosterReq)
	posterMap := s.GetItemModel().GetItemPosterMap()
	rsp := &proto.GetPosterRsp{
		Status:   proto.StatusCode_StatusCode_Ok,
		Posters:  make([]*proto.PosterInstance, 0, len(posterMap)),
		TotalNum: uint32(len(posterMap)),
		EndIndex: uint32(len(posterMap)),
	}
	defer g.send(s, msg.PacketId, rsp)
	for _, v := range posterMap {
		alg.AddList(&rsp.Posters, v.PosterInstance())
	}
}

func (g *Game) PosterIllustrationList(s *model.Player, msg *alg.GameMsg) {
	posterMap := s.GetItemModel().GetItemPosterMap()
	rsp := &proto.PosterIllustrationListRsp{
		Status:              proto.StatusCode_StatusCode_Ok,
		PosterIllustrations: make([]*proto.PosterIllustration, 0, len(posterMap)),
	}
	defer g.send(s, msg.PacketId, rsp)
	states := s.PosterIllustrationStates()
	for id, status := range states {
		if cfg := gdconf.GetPosterAllInfo(id); cfg != nil && cfg.PosterIllustration != nil && cfg.PosterIllustration.IsShow {
			rsp.PosterIllustrations = append(rsp.PosterIllustrations, &proto.PosterIllustration{PosterIllustrationId: id, Status: status})
		}
	}
	sort.Slice(rsp.PosterIllustrations, func(i, j int) bool {
		return rsp.PosterIllustrations[i].PosterIllustrationId < rsp.PosterIllustrations[j].PosterIllustrationId
	})
}

func (g *Game) PosterIllustrationReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.PosterIllustrationRewardReq)
	rsp := &proto.PosterIllustrationRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	if msg.PacketId != 0 {
		if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
			if previous, ok := cached.(*proto.PosterIllustrationRewardRsp); ok {
				restoreReply(rsp, previous)
			}
			return
		}
	}
	var changed []*proto.ItemDetail
	rsp.Items, changed, rsp.Status = s.ClaimPosterIllustration(req.PosterIllustrationId)
	if rsp.Status == proto.StatusCode_StatusCode_Ok {
		rsp.PosterIllustration = &proto.PosterIllustration{PosterIllustrationId: req.PosterIllustrationId, Status: proto.RewardStatus_RewardStatus_Reward}
		if msg.PacketId != 0 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		s.SetActiveTime()
		g.PackNoticeByItems(s, changed)
	}
}
