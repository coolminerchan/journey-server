package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"strconv"
)

func initialConfigID(key string) uint32 {
	row := gdconf.GetGlobalConfigConfigure(key)
	if row == nil || len(row.Values) != 1 {
		return 0
	}
	id, err := strconv.ParseUint(row.Values[0], 10, 32)
	if err != nil {
		return 0
	}
	return uint32(id)
}

func (g *Game) grantPrologue(s *model.Player) ([]*proto.ItemDetail, proto.StatusCode) {
	if s.PrologueRewarded {
		return nil, 1
	}
	initial := initialConfigID("InitialQuest")
	reward := initialConfigID("InitialReward")
	cfg := gdconf.GetQuestInfos()[initial]
	if cfg == nil || reward == 0 || cfg.Config.NewType != 1 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	const journal = 100000021
	entries, ok := questRewardPool(reward, progressLevel(s))
	if !ok {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	hasJournal := false
	for _, r := range entries {
		if r.ItemID == journal && r.ItemNum == 1 {
			hasJournal = true
		}
	}
	if !hasJournal {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	changedQuests := map[uint32]bool{}
	items, changed, status := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		bag := p.GetItemModel()
		grants := []gdconf.ActivityReward{}
		if owned := bag.GetItemBaseInfo(journal); owned == nil || owned.Num <= 0 {
			for _, r := range entries {
				if item := bag.GetItemBaseInfo(r.ItemID); item != nil {
					r.ItemNum -= item.Num
				} else if p.OwnsShopItem(r.ItemID) {
					r.ItemNum--
				}
				if r.ItemNum > 0 {
					grants = append(grants, r)
				}
			}
		}
		return p.ActivityTransaction(nil, grants, func(next *model.Player) proto.StatusCode {
			started := false
			for _, step := range gdconf.GetQuestChain(uint32(cfg.Config.QuestGroup)) {
				if old := next.BaseQuestRecord(uint32(step.Config.ID)); old != nil && old.Status >= 1 {
					started = true
					break
				}
			}
			if !started {
				if next.QuestSourceAmbiguous(initial) {
					return proto.StatusCode_StatusCode_BadReq
				}
				if _, ok := initializeQuest(next, cfg); !ok {
					return proto.StatusCode_StatusCode_CfgNotFound
				}
				changedQuests[initial] = true
			}
			next.PrologueRewarded = true
			return 1
		})
	})
	if status == 1 {
		g.questNotice(s, changedQuests, changed)
	}
	return items, status
}
