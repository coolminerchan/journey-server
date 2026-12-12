package game

import (
	"encoding/json"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) ensureDailyQuestActivation(s *model.Player, now time.Time, notify bool) proto.StatusCode {
	if state := s.DailyQuests; state != nil && state.Version == 1 && state.Initialized && state.ActiveDay == model.DailyQuestDayKey(now) && state.ActiveWeek == model.DailyQuestWeekKey(now) {
		return 1
	}
	_, _, code := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return nil, nil, p.EnsureDailyQuestsAt(now)
	})
	if code == 1 && notify {
		g.dailyQuestNotice(s, now, true)
	}
	return code
}

// Only committed task rounds are published. A late legacy positive action is
// saved before its notice; failed writes keep it pending and never pay a claim.
func (g *Game) dailyQuestNotice(s *model.Player, now time.Time, force bool) {
	if s.DailyQuests == nil || s.DailyQuests.Version != 1 || s.DailyQuests.ActiveDay != model.DailyQuestDayKey(now) || s.DailyQuests.ActiveWeek != model.DailyQuestWeekKey(now) {
		return
	}
	digest := s.DailyQuestDigestAt(now)
	if !force && s.DailyQuestSent == digest {
		return
	}
	if s.DailyQuestSent != digest {
		raw, err := json.Marshal(s)
		if err != nil || db.CommitRewardSnapshot(s.UserId, raw, nil) != nil {
			return
		}
	}
	g.send(s, 0, s.DailyQuestNoticeAt(now))
	s.DailyQuestSent = digest
}

func (g *Game) claimDailyQuest(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ClaimQuestRewardReq)
	rsp := &proto.ClaimQuestRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer func() { g.send(s, msg.PacketId, rsp); g.dailyQuestNotice(s, time.Now(), true) }()
	if req.QuestType != 4 {
		return
	}
	if msg.PacketId != 0 {
		if cached, ok := s.LifeActionReplay(msg.PacketId, req); ok {
			if old, valid := cached.(*proto.ClaimQuestRewardRsp); valid {
				restoreReply(rsp, old)
			}
			return
		}
	}
	var changed []*proto.ItemDetail
	rsp.Quest, rsp.Items, changed, rsp.Status = s.ClaimDailyQuestAt(req.QuestId, time.Now())
	if rsp.Status == 1 {
		if len(changed) > 0 {
			g.PackNoticeByItems(s, changed)
		}
		if msg.PacketId != 0 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
	}
}
