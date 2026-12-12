package game

import (
	"errors"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
	"strconv"
	"time"
)

func mailBrief(row *db.OFMail) (*proto.MailBriefData, error) {
	awards, err := row.Awards()
	if err != nil {
		return nil, err
	}
	mail := &proto.MailBriefData{MailId: row.ID, MailState: proto.MailState_MailState_Unread,
		Sender: row.Sender, SendTime: row.SentAt, ContentType: proto.MailContentType_MailContentType_Text,
		Title: row.Title, Content: row.Content, OverdueDay: uint32(max(1, (row.ExpiresAt-row.SentAt)/86400)), CollectStatus: row.Collected}
	if row.Claimed {
		mail.MailState = proto.MailState_MailState_Claimed
	} else if row.Readed {
		mail.MailState = proto.MailState_MailState_Unclaim
	}
	for _, award := range awards {
		mail.Items = append(mail.Items, &proto.BaseItem{ItemId: award.ItemID, Num: award.Num})
	}
	return mail, nil
}

func (g *Game) receiveMailNotice(s *model.Player, row *db.OFMail) {
	mail, err := mailBrief(row)
	if err == nil {
		g.send(s, 0, &proto.ReceiveMailNotice{Status: 1, Mail: mail})
	}
}

func (g *Game) ensureWelcomeBadgeMail(s *model.Player, now time.Time) {
	letters, err := db.IssueWelcomeBadgeMails(s.UserId, now)
	if err != nil {
		log.Game.Warnf("玩家%v的入服徽章邮件暂未发送：%v", s.UserId, err)
		return
	}
	for _, letter := range letters {
		g.receiveMailNotice(s, letter)
	}
}

func mailBriefs(rows []*db.OFMail) ([]*proto.MailBriefData, error) {
	result := make([]*proto.MailBriefData, 0, len(rows))
	for _, row := range rows {
		if row.Deleted {
			continue
		}
		value, err := mailBrief(row)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, nil
}

func (g *Game) GetMails(s *model.Player, msg *alg.GameMsg) {
	rsp := &proto.GetMailsRsp{Status: proto.StatusCode_StatusCode_SysErr, Mails: []*proto.MailBriefData{}}
	defer g.send(s, msg.PacketId, rsp)
	now := time.Now()
	g.ensureWelcomeBadgeMail(s, now)
	if err := g.ensureDailyMail(s, now); err != nil {
		return
	}
	rows, err := db.GetPlayerMails(s.UserId, now)
	if err != nil {
		return
	}
	rsp.Mails, err = mailBriefs(rows)
	if err == nil {
		rsp.Status = 1
	}
}

func mailCollectLimit() uint32 {
	cfg := gdconf.GetGlobalConfigConfigure("Mail_CollectMax_Count")
	if cfg == nil || len(cfg.Values) != 1 {
		return 0
	}
	value, err := strconv.ParseUint(cfg.Values[0], 10, 32)
	if err != nil || value == 0 || value > 1000 {
		return 0
	}
	return uint32(value)
}

func (g *Game) OperateMails(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.OperateMailsReq)
	rsp := &proto.OperateMailsRsp{Status: proto.StatusCode_StatusCode_BadReq, Mails: []*proto.MailBriefData{}, ClaimResult: []*proto.ItemDetail{}, DeletedMailIds: []uint32{}, OperateType: req.OperateType}
	if previous, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if previous != nil {
			g.send(s, msg.PacketId, previous)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	var changed []*proto.ItemDetail
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
		if changed != nil {
			g.notifyDungeonRewards(s, changed)
		}
	}()
	now := time.Now()
	rows, err := db.GetPlayerMails(s.UserId, now)
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	// Validate response projection before committing any mutation. Known rows
	// then supply the post-commit response without a fallible second DB read.
	if _, err = mailBriefs(rows); err != nil {
		rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
		return
	}
	var selected *db.OFMail
	for _, row := range rows {
		if row.ID == req.MailId {
			selected = row
		}
	}
	switch req.OperateType {
	case proto.MailOperateType_MailOperateType_Read:
		if selected == nil {
			rsp.Status = proto.StatusCode_StatusCode_MailNotExist
			return
		}
		err = db.ReadPlayerMail(s.UserId, req.MailId, now)
		if err == nil {
			selected.Readed = true
		}
	case proto.MailOperateType_MailOperateType_DeleteAllReaded:
		if req.MailId != 0 {
			return
		}
		rsp.DeletedMailIds, err = db.DeleteReadPlayerMails(s.UserId, now)
		if err == nil {
			removed := map[uint32]bool{}
			for _, id := range rsp.DeletedMailIds {
				removed[id] = true
			}
			for _, r := range rows {
				if removed[r.ID] {
					r.Deleted = true
				}
			}
		}
	case proto.MailOperateType_MailOperateType_Claim, proto.MailOperateType_MailOperateType_ClaimAll:
		if req.OperateType == proto.MailOperateType_MailOperateType_Claim && selected == nil {
			rsp.Status = proto.StatusCode_StatusCode_MailNotExist
			return
		}
		if req.OperateType == proto.MailOperateType_MailOperateType_ClaimAll && req.MailId != 0 {
			return
		}
		var eligible []*db.OFMail
		for _, row := range rows {
			if !row.Claimed && (req.OperateType == proto.MailOperateType_MailOperateType_ClaimAll || row.ID == req.MailId) {
				awards, err := row.Awards()
				if err != nil {
					rsp.Status = proto.StatusCode_StatusCode_CfgNotFound
					return
				}
				if len(awards) > 0 {
					eligible = append(eligible, row)
				}
			}
		}
		rsp.ClaimResult, changed, rsp.Status = s.ClaimMailAttachments(eligible, now)
		if rsp.Status != 1 {
			return
		}
		for _, row := range eligible {
			row.Claimed, row.Readed = true, true
		}
	case proto.MailOperateType_MailOperateType_Collect:
		if selected == nil {
			rsp.Status = proto.StatusCode_StatusCode_MailNotExist
			return
		}
		rsp.CollectStatus, err = db.CollectPlayerMail(s.UserId, req.MailId, now, mailCollectLimit())
		if errors.Is(err, db.ErrMailCollectLimit) {
			rsp.Status = proto.StatusCode_StatusCode_MailCollectNumLimit
			return
		}
		if err == nil {
			selected.Collected = rsp.CollectStatus
		}
	default:
		return
	}
	if err != nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return
	}
	rsp.Mails, _ = mailBriefs(rows)
	rsp.Status = 1
}
