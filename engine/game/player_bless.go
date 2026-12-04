package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"slices"
)

func (g *Game) BlessTreeNotice(s *model.Player) {
	notice := &proto.BlessTreeNotice{
		Status: proto.StatusCode_StatusCode_Ok,
		Tress:  make(map[uint32]*proto.PlayerBlessTreeInfo),
	}
	if c := gdconf.GetActivityCatalog(); c != nil {
		for id := range c.BlessPages {
			notice.Tress[id] = &proto.PlayerBlessTreeInfo{TreeIds: []uint32{}}
		}
	}
	for id, ids := range s.BlessingTrees {
		notice.Tress[id] = &proto.PlayerBlessTreeInfo{TreeIds: append([]uint32{}, ids...)}
	}
	g.send(s, 0, notice)
}

func (g *Game) BlessTree(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BlessTreeReq)
	rsp := &proto.BlessTreeRsp{Status: proto.StatusCode_StatusCode_BadReq, DefId: req.DefId}
	defer g.send(s, msg.PacketId, rsp)
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return
	}
	if _, ok := c.BlessPages[req.DefId]; !ok {
		return
	}
	rsp.Status = proto.StatusCode_StatusCode_Ok
	rsp.Tress = &proto.PlayerBlessTreeInfo{TreeIds: append([]uint32{}, s.BlessingTrees[req.DefId]...)}
}
func unlockBlessNode(s *model.Player, c *gdconf.ActivityCatalog, def, nodeID uint32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	page, ok := c.BlessPages[def]
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	var node *gdconf.BlessNode
	for i := range page.BlessingTreeInfoGroupInfo {
		if page.BlessingTreeInfoGroupInfo[i].BoxID == nodeID {
			node = &page.BlessingTreeInfoGroupInfo[i]
			break
		}
	}
	if node == nil || nodeID == 0 || node.ItemID == 0 || node.ItemCount < 1 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	check := func(p *model.Player) proto.StatusCode {
		if slices.Contains(p.BlessingTrees[def], nodeID) {
			return proto.StatusCode_StatusCode_PlayerBlessTreeExist
		}
		if node.RelateBoxID != 0 && !slices.Contains(p.BlessingTrees[def], node.RelateBoxID) {
			return proto.StatusCode_StatusCode_PlayerBlessNeedNode
		}
		return proto.StatusCode_StatusCode_Ok
	}
	if status := check(s); status != proto.StatusCode_StatusCode_Ok {
		return nil, nil, status
	}
	return s.QuestRewardSnapshot(func(staged *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		return staged.BlessingNodeTransaction(def, nodeID, map[uint32]int64{node.ItemID: node.ItemCount}, gdconf.ActivityReward{ItemID: node.RewardItemID, ItemNum: node.RewardItemCount}, func(p *model.Player) proto.StatusCode {
			if status := check(p); status != proto.StatusCode_StatusCode_Ok {
				return status
			}
			if p.BlessingTrees == nil {
				p.BlessingTrees = map[uint32][]uint32{}
			}
			p.BlessingTrees[def] = append(p.BlessingTrees[def], nodeID)
			return proto.StatusCode_StatusCode_Ok
		})
	})
}
func (g *Game) BlessTreeUnlock(s *model.Player, msg *alg.GameMsg) {
	req := msg.Body.(*proto.BlessTreeUnlockReq)
	rsp := &proto.BlessTreeUnlockRsp{Status: proto.StatusCode_StatusCode_BadReq, DefId: req.DefId, TreeId: req.TreeId}
	if cached, handled := s.LifeActionReplay(msg.PacketId, req); handled {
		if cached != nil {
			g.send(s, msg.PacketId, cached)
		} else {
			g.send(s, msg.PacketId, rsp)
		}
		return
	}
	defer func() {
		if rsp.Status == 1 {
			s.RememberLifeAction(msg.PacketId, req, rsp)
		}
		g.send(s, msg.PacketId, rsp)
	}()
	c := gdconf.GetActivityCatalog()
	if c == nil {
		return
	}
	items, changed, status := unlockBlessNode(s, c, req.DefId, req.TreeId)
	rsp.Status = status
	if status == proto.StatusCode_StatusCode_Ok {
		rsp.Rewards = items
		g.PackNoticeByItems(s, changed)
		g.BlessTreeNotice(s)
		s.SetActiveTime()
	}
}
