package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (g *Game) ActivityUploadWishTxt(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ActivityUploadWishTxtReq)
	rsp := &proto.ActivityUploadWishTxtRsp{Status: proto.StatusCode_StatusCode_ActivityClose, ActivityId: req.ActivityId}
	defer g.send(s, msg.PacketId, rsp)
	_, _, active := activeActivity(req.ActivityId, 4)
	if !active || !slices.Contains(gdconf.GetActivityPolicy().AnniversaryWishActivities, req.ActivityId) {
		return
	}
	if !utf8.ValidString(req.Txt) || strings.TrimSpace(req.Txt) == "" || len(req.Txt) > 1024 || strings.IndexFunc(req.Txt, unicode.IsControl) >= 0 {
		rsp.Status = proto.StatusCode_StatusCode_BadReq
		return
	}
	_, _, rsp.Status = s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		p.ActivityPeriod(req.ActivityId).WishText = req.Txt
		return nil, nil, 1
	})
	if rsp.Status == 1 {
		rsp.Txt = req.Txt
		g.activityNotices(s)
	}
}
