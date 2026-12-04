package game

import (
	"encoding/json"
	"fmt"
	"time"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

func (g *Game) ensureRandomTaskActivation(s *model.Player, now time.Time, notify bool) proto.StatusCode {
	if s.RandomTaskDayAt(now) != nil && s.RandomTasks.ReviewedDay == model.RandomTaskDayKey(now) {
		return 1
	}
	mail, code := s.RolloverRandomTasks(now, func(rewardID uint32) ([]gdconf.ActivityReward, bool) {
		return questRewardPool(rewardID, progressLevel(s))
	})
	if code == 1 && notify && mail != nil {
		g.receiveMailNotice(s, mail)
	}
	if code == 1 && notify {
		g.randomTaskNotice(s, now, true)
	}
	return code
}

// A few legacy successful actions record their progress after their inventory
// snapshot. Persist that positive event before publishing its quest notice.
// A failed write keeps the in-memory event pending for the next loop tick.
func (g *Game) randomTaskNotice(s *model.Player, now time.Time, force bool) {
	day := s.RandomTaskDayAt(now)
	if day == nil {
		return
	}
	digest := s.RandomTaskDigestAt(now)
	if !force && s.RandomTaskSent == digest {
		return
	}
	if s.RandomTaskSent != digest {
		raw, err := json.Marshal(s)
		if err != nil || db.CommitRewardSnapshot(s.UserId, raw, nil) != nil {
			return
		}
	}
	q := &proto.QuestNotice{Status: 1, Quests: s.RandomTaskProjectionAt(now)}
	// Conditions arrive before the four-slot list is refreshed. Both views are
	// derived from the same committed dated state, never from the old archive.
	g.send(s, 0, q)
	g.send(s, 0, s.RandomTaskNoticeAt(now))
	s.RandomTaskSent = digest
}

func (g *Game) DailyTaskExchange(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.DailyTaskExchangeReq)
	key := fmt.Sprintf("%s/%d", s.LoginUUID, msg.PacketId)
	if msg.PacketId == 0 {
		g.send(s, msg.PacketId, &proto.DailyTaskExchangeRsp{Status: proto.StatusCode_StatusCode_BadReq})
		return
	}
	rsp, notice := s.ExchangeRandomFragmentsAt(time.Now(), req.ExchangeAll, key)
	g.send(s, msg.PacketId, rsp)
	if rsp.Status == 1 {
		if len(notice) > 0 {
			g.PackNoticeByItems(s, notice)
		}
	}
	// The response may be a cached committed receipt. Follow it with today's
	// authoritative affordability; failed new-day/SQL writes publish no view.
	if rsp.Status != proto.StatusCode_StatusCode_SysErr {
		g.randomTaskNotice(s, time.Now(), true)
	}
}

func (g *Game) claimRandomTask(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ClaimQuestRewardReq)
	rsp := &proto.ClaimQuestRewardRsp{Status: proto.StatusCode_StatusCode_BadReq}
	defer func() { g.send(s, msg.PacketId, rsp); g.randomTaskNotice(s, time.Now(), true) }()
	if req.QuestType != 7 {
		return
	}
	now := time.Now()
	var notice []*proto.ItemDetail
	items, delta, code := s.QuestRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if code := p.ActivateRandomTasksAt(now); code != 1 {
			return nil, nil, code
		}
		day, c := p.RandomTaskDayAt(now), gdconf.GetRandomTasks()
		d, ok := c.Tasks[req.QuestId]
		q := p.RandomTaskQuestAt(req.QuestId, now)
		if !ok || q == nil {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if day.Claims[req.QuestId] || q.Status == 3 {
			return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
		}
		if q.Status != 2 || len(q.Conditions) != 1 || q.Conditions[0].ConditionId != d.ConditionID || q.Conditions[0].Progress < d.Target || q.Conditions[0].Status != 2 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		total := p.RandomTasks.Totals[req.QuestId]
		if total == nil || total.Claimed == ^uint32(0) {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		rewards, ok := questRewardPool(d.RewardID, progressLevel(p))
		if !ok {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		return p.ActivityTransaction(nil, rewards, func(q *model.Player) proto.StatusCode {
			d := q.RandomTaskDayAt(now)
			row := d.Quests[req.QuestId]
			total := q.RandomTasks.Totals[req.QuestId]
			total.Claimed++
			row.BonusTimes = total.Claimed
			row.Status = 3
			for _, condition := range row.Conditions {
				condition.Status = 3
			}
			if d.Claims == nil {
				d.Claims = map[uint32]bool{}
			}
			d.Claims[req.QuestId] = true
			return 1
		})
	})
	rsp.Status = code
	if code == 1 {
		rsp.Items = items
		notice = delta
		rsp.Quest = s.RandomTaskQuestAt(req.QuestId, now)
		if len(notice) > 0 {
			g.PackNoticeByItems(s, notice)
		}
	}
}
