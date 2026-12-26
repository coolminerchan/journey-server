package game

import (
	"slices"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

// Both requests derive the same entitlements from the current save. A role
// acquired before this fix must not have to gain another level or consume a token.
func unlockedPortraits(s *model.Player) []uint32 {
	items := s.GetItemModel()
	owned := items.GetItemHeadMap()
	heads := make([]uint32, 0, len(owned)+1)
	for _, row := range gdconf.PortraitRows() {
		if row == nil || row.ID <= 0 || row.HeadID != row.ID {
			continue
		}
		id := uint32(row.ID)
		item := gdconf.GetItemConfigure(id)
		if item == nil || item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Head) {
			continue
		}
		allowed := owned[id] != nil || (row.AchieveConditionID == 0 && id == 41101)
		if !allowed && row.AchieveConditionID > 0 {
			condition := gdconf.GetAchieveConfigure(uint32(row.AchieveConditionID))
			if condition == nil || condition.NewFunctionOfAchievement != 21 || len(condition.Param) != 1 || condition.Param[0] <= 0 || condition.CountParam <= 0 {
				continue
			}
			target := uint32(condition.Param[0])
			switch condition.NewAchieveCondition {
			case 35:
				if s.Character != nil {
					actor := s.Character.CharacterMap[target]
					allowed = actor != nil && actor.CharacterId == target && actor.Level >= uint32(condition.CountParam)
				}
			case 2:
				// Some imported saves store the portrait token as a base item.
				token := items.ItemBaseInfo[target]
				allowed = target == id && token != nil && token.ItemId == id && token.Num >= int64(condition.CountParam)
			}
		}
		if allowed {
			heads = append(heads, id)
		}
	}
	slices.Sort(heads)
	return slices.Compact(heads)
}

func (g *Game) ChangeHead(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.ChangeHeadRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer g.send(s, msg.PacketId, rsp)
	req, ok := msg.Body.(*proto.ChangeHeadReq)
	if !ok || req.GetHead() == 0 {
		return
	}
	if !slices.Contains(unlockedPortraits(s), req.Head) {
		rsp.Status = proto.StatusCode_StatusCode_HeadNotUnlock
		return
	}
	if err := db.UpGameBasic(s.UserId, func(b *db.OFGameBasic) bool {
		b.Head = req.Head
		return true
	}); err != nil {
		rsp.Status = proto.StatusCode_StatusCode_PlayerNotFound
		return
	}
	rsp.Status = proto.StatusCode_StatusCode_Ok
	rsp.Head = req.Head
}
