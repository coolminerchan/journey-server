package game

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (g *Game) ExploreInit(s *model.Player, msg *alg.GameMsg) {
	normal, activity := s.ExploreLists()
	rsp := &proto.ExploreInitRsp{Status: 1, Explore: normal, ActivityExplore: activity}
	defer g.send(s, msg.PacketId, rsp)
}

func (g *Game) exploreMutation(s *model.Player, msg *alg.GameMsg, rsp pb.Message, change func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode), finish func([]*proto.ItemDetail, proto.StatusCode)) {
	req := msg.Body.(pb.Message)
	if cached, replay := s.LifeActionReplay(msg.PacketId, req); replay {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			finish(nil, proto.StatusCode_StatusCode_BadReq)
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	items, changed, status := change()
	finish(items, status)
	if status == 1 {
		s.RememberLifeAction(msg.PacketId, req, rsp)
	}
	g.send(s, msg.PacketId, rsp)
	if status == 1 {
		g.notifyCommittedRewards(s, changed)
	}
}
func (g *Game) Explore(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ExploreReq)
	rsp := &proto.ExploreRsp{IsActivity: req.IsActivity}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.ExploreStartAt(req.ExploreId, req.IsActivity, time.Now())
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.Explore = s.ExploreView(req.ExploreId, req.IsActivity)
	})
}
func (g *Game) ExploreQuickFinish(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ExploreQuickFinishReq)
	rsp := &proto.ExploreQuickFinishRsp{IsActivity: req.IsActivity}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.ExploreQuickAt(req.ExploreId, req.IsActivity, time.Now())
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.Explore = s.ExploreView(req.ExploreId, req.IsActivity)
	})
}
func (g *Game) ExploreCancel(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ExploreCancelReq)
	rsp := &proto.ExploreCancelRsp{ExploreId: req.ExploreId, IsActivity: req.IsActivity}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.ExploreCancelAt(req.ExploreId, req.IsActivity, time.Now())
	}, func(_ []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.Explore = s.ExploreView(req.ExploreId, req.IsActivity)
	})
}
func (g *Game) ExploreReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ExploreRewardReq)
	rsp := &proto.ExploreRewardRsp{ExploreId: req.ExploreId, IsActivity: req.IsActivity}
	oldInterval := s.CurrentInterval
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.ExploreRewardAt(req.ExploreId, req.IsActivity, false, time.Now())
	}, func(items []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.RewardItem = items
		rsp.Explore = s.ExploreView(req.ExploreId, req.IsActivity)
		if status == 1 && oldInterval != s.CurrentInterval {
			if row := s.CurrentIntervalState(); row != nil {
				rsp.IntervalId = row.ID
			}
		}
	})
}
func (g *Game) ExploreCollectReward(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.ExploreCollectRewardReq)
	rsp := &proto.ExploreCollectRewardRsp{ExploreId: req.ExploreId, IsActivity: req.IsActivity}
	g.exploreMutation(s, msg, rsp, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return s.ExploreRewardAt(req.ExploreId, req.IsActivity, true, time.Now())
	}, func(items []*proto.ItemDetail, status proto.StatusCode) {
		rsp.Status = status
		rsp.RewardItem = items
		rsp.Explore = s.ExploreView(req.ExploreId, req.IsActivity)
	})
}
