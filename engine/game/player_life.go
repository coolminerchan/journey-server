package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) GetLifeInfo(s *model.Player, msg *alg.GameMsg) {
	g.settleLife(s)
	req := msg.Body.(*proto.GetLifeInfoReq)
	rsp := s.GetLifeInfo(req.GetLifeType())
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) GetLifeSkill(s *model.Player, msg *alg.GameMsg) {
	g.settleLife(s)
	req := msg.Body.(*proto.GetLifeSkillReq)
	life := s.GetLifeInfo(req.LifeType)
	g.send(s, msg.PacketId, &proto.GetLifeSkillRsp{
		Status: life.Status, LifeType: req.LifeType, SkillInfo: life.GetLifeSkill().GetLifeSkillInfo(),
	})
}

func (g *Game) GetLifeAchieve(s *model.Player, msg *alg.GameMsg) {
	g.settleLife(s)
	req := msg.Body.(*proto.GetLifeAchieveReq)
	life := s.GetLifeInfo(req.LifeType)
	achievements := life.LifeAchieve
	if achievements == nil {
		achievements = &proto.LifeAchieve{LifeType: req.LifeType}
	}
	g.send(s, msg.PacketId, &proto.GetLifeAchieveRsp{Status: life.Status, LifeAchieve: achievements})
}

func (g *Game) GetOneTypeLifePictorialBookCount(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.GetOneTypeLifePictorialBookCountReq)
	if req.LifeType == proto.LifeType_LifeType_Sewing {
		g.sendSewingPrerequisites(s)
	}
	counts := s.LifePictorialCounts(req.LifeType)
	status := proto.StatusCode_StatusCode_Ok
	if req.LifeType < proto.LifeType_LifeType_Cooking || req.LifeType > proto.LifeType_LifeType_Gathering {
		status = proto.StatusCode_StatusCode_BadReq
	}
	// Only locally recorded production is counted. Imported achievement
	// thresholds are not historical crafting counts.
	g.send(s, msg.PacketId, &proto.GetOneTypeLifePictorialBookCountRsp{
		Status: status, LifeAchieveCountLst: counts,
	})
}

func (g *Game) Handicraft(s *model.Player, msg *alg.GameMsg) {
	g.production(s, msg, proto.LifeType_LifeType_Handicraft, msg.Body.(*proto.HandicraftReq).HandicraftId)
}

// Unsupported mutation APIs must fail explicitly instead of leaving the
// client's type-B request pending forever. They never debit or grant items.
func (g *Game) UnavailableLifeAction(s *model.Player, msg *alg.GameMsg) {
	status := proto.StatusCode_StatusCode_ModuleClose
	switch msg.Body.(type) {
	case *proto.MakePropReq:
		g.send(s, msg.PacketId, &proto.MakePropRsp{Status: status})
	case *proto.CookingFoodReq:
		g.send(s, msg.PacketId, &proto.CookingFoodRsp{Status: status})
	case *proto.SewingReq:
		g.send(s, msg.PacketId, &proto.SewingRsp{Status: status})
	case *proto.FishingReq:
		g.send(s, msg.PacketId, &proto.FishingRsp{Status: status})
	case *proto.LifeLeveUpReq:
		g.send(s, msg.PacketId, &proto.LifeLeveUpRsp{Status: status})
	case *proto.LifeSkillLevelUpReq:
		g.send(s, msg.PacketId, &proto.LifeSkillLevelUpRsp{Status: status})
	case *proto.GetLifeAchievementRewardReq:
		g.send(s, msg.PacketId, &proto.GetLifeAchievementRewardRsp{Status: status})
	}
}
