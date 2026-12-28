package model

import (
	"encoding/json"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
)

// Reading the catalog never creates ownership or changes a captured claim.
func (s *Player) PosterIllustrationStates() map[uint32]proto.RewardStatus {
	states := map[uint32]proto.RewardStatus{}
	if s.GameplayProgress != nil {
		for id, status := range s.GameplayProgress.PosterStates {
			states[id] = status
		}
	}
	if s.Item != nil {
		for _, poster := range s.Item.ItemPosterMap {
			if poster == nil {
				continue
			}
			cfg := gdconf.GetPosterAllInfo(poster.PosterId)
			if cfg == nil || cfg.PosterInfo == nil || cfg.PosterIllustration == nil || !cfg.PosterIllustration.IsShow {
				continue
			}
			id := uint32(cfg.PosterInfo.IllustrationID)
			if _, exists := states[id]; !exists {
				states[id] = proto.RewardStatus_RewardStatus_NotReward
			}
		}
	}
	return states
}

func (s *Player) ClaimPosterIllustration(id uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	cfg := gdconf.GetPosterAllInfo(id)
	item := gdconf.GetItemConfigure(id)
	if cfg == nil || cfg.PosterInfo == nil || cfg.PosterIllustration == nil || !cfg.PosterIllustration.IsShow || uint32(cfg.PosterInfo.IllustrationID) != id || item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Poster) {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	state, owned := s.PosterIllustrationStates()[id]
	if !owned {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	if state == proto.RewardStatus_RewardStatus_Reward {
		return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
	}
	if state != proto.RewardStatus_RewardStatus_NotReward {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	// Separate successful official SR and SSR illustration claims both award
	// currency 102 x10. This is not the gacha duplicate-poster compensation.
	if item.Quality != 3 && item.Quality != 4 {
		return nil, nil, proto.StatusCode_StatusCode_ModuleClose
	}
	if currency := gdconf.GetItemConfigure(102); currency == nil || currency.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Currency) {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	shadow := &Player{UserId: s.UserId}
	if json.Unmarshal(raw, shadow) != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	granted, changed, status := shadow.ActivityTransaction(nil, []gdconf.ActivityReward{{ItemID: 102, ItemNum: 10}}, func(p *Player) proto.StatusCode {
		if state, ok := p.PosterIllustrationStates()[id]; !ok || state != proto.RewardStatus_RewardStatus_NotReward {
			return proto.StatusCode_StatusCode_AlreadyGotReward
		}
		h := p.GameplayState()
		if h.PosterStates == nil {
			h.PosterStates = map[uint32]proto.RewardStatus{}
		}
		h.PosterStates[id] = proto.RewardStatus_RewardStatus_Reward
		p.RecordActivityEvent(161, id, 1)
		return proto.StatusCode_StatusCode_Ok
	})
	if status != proto.StatusCode_StatusCode_Ok {
		return nil, nil, status
	}
	// Persist currency and claim in one snapshot before publishing either to the
	// live player. Failed configuration/storage cannot grant or mark the claim.
	raw, err = json.Marshal(shadow)
	if err != nil || db.CommitRewardSnapshot(s.UserId, raw, nil) != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	publishActivityPlayer(s, shadow)
	return granted, changed, proto.StatusCode_StatusCode_Ok
}
