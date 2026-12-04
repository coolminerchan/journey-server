package game

import (
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/log"
	"time"
)

func shanghaiMailDay(now time.Time) string {
	return now.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
}

func (g *Game) dailyMailTick(now time.Time) {
	policy := gdconf.GetDailyMailPolicy()
	if policy == nil || !policy.Enabled || g.dailyMailDay == shanghaiMailDay(now) || now.Before(g.dailyMailRetryAt) {
		return
	}
	issued, err := db.IssueDailyTestMails(now, 0, policy.Amount, policy.Sender, policy.Title, policy.Content)
	if err != nil {
		g.dailyMailRetryAt = now.Add(time.Minute)
		log.Game.Errorf("本服每日测试邮件发送失败，稍后重试：%v", err)
		return
	}
	g.dailyMailDay = shanghaiMailDay(now)
	g.dailyMailRetryAt = time.Time{}
	for _, row := range issued {
		if player := g.userMap[row.UserID]; player != nil && player.Online && !player.NetFreeze {
			g.receiveMailNotice(player, row)
		}
	}
}

func (g *Game) ensureDailyMail(s *model.Player, now time.Time) error {
	policy := gdconf.GetDailyMailPolicy()
	if policy == nil || !policy.Enabled {
		return nil
	}
	issued, err := db.IssueDailyTestMails(now, s.UserId, policy.Amount, policy.Sender, policy.Title, policy.Content)
	if err != nil {
		return err
	}
	for _, mail := range issued {
		g.receiveMailNotice(s, mail)
	}
	return nil
}
