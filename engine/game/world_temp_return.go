package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

// Called only after the real destination channel and scene unlock have passed
// admission checks. An RPC's scene number alone cannot make inventory settle.
func (g *Game) storeWorldTempOnCityEntry(s *model.Player, destination *ChannelInfo) ([]*proto.ItemDetail, proto.StatusCode) {
	if s.WorldTemp == nil || len(s.WorldTemp.Items) == 0 {
		return nil, 1
	}
	if destination == nil || destination.SceneInfo == nil || !gdconf.IsMainCityScene(destination.SceneInfo.SceneId) {
		return nil, 1
	}
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.Player != s {
		return nil, proto.StatusCode_StatusCode_PlayerNotInChannel
	}
	_, changed, status := s.WorldRewardSnapshot(func(shadow *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return shadow.StoreWorldTemp()
	})
	return changed, status
}

func (g *Game) worldTempStoreNotice(s *model.Player, changed []*proto.ItemDetail) {
	if len(changed) == 0 {
		return
	}
	items := append([]*proto.ItemDetail(nil), changed...)
	// Clear the old world slots, then restore any independently pending dungeon
	// entries. Never erase another temporary source merely to close this bag.
	for _, item := range s.PendingTempPack().ItemInfos {
		items = append(items, &proto.ItemDetail{MainItem: item, PackType: proto.PackType_PackType_TempPack})
	}
	g.send(s, 0, &proto.PackNotice{Status: 1, Items: items, IsClearTempPack: true, TempPackMaxSize: 30})
	g.notifyAbilityUnlocks(s, changed)
	s.SetActiveTime()
}

// A previous engine may have saved a world bag while the player was already in
// town. Recover it before the normal full PackNotice, using the actual prepared
// login scene/channel. Storage failure keeps the bag in that full snapshot.
func (g *Game) recoverCityWorldTemp(s *model.Player) {
	if s.WorldTemp == nil || len(s.WorldTemp.Items) == 0 {
		return
	}
	sp := g.getWordInfo().getScenePlayer(s)
	if sp == nil || sp.Player != s || sp.CurScene == nil || !gdconf.IsMainCityScene(sp.CurScene.GetSceneId()) {
		return
	}
	destination, err := g.getWordInfo().getChannel(sp.CurScene.GetSceneId(), sp.ChannelId)
	if err != nil || destination == nil {
		return
	}
	if _, status := g.storeWorldTempOnCityEntry(s, destination); status != 1 {
		log.Game.Warnf("World temporary bag recovery retained pending gear, status:%d", status)
	}
}
