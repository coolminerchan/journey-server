package game

import (
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
)

type restaurantSession struct {
	state *model.RestaurantState
	cfg   *gdconf.RestaurantConfig
}

func (r restaurantSession) newOrders() bool {
	stage := r.cfg.Stages[r.state.Stage]
	if stage == nil {
		return false
	}
	var orders []model.RestaurantOrder
	for _, customer := range stage.RestaurantDungeonGroupInfo {
		var foods []uint32
		for id, food := range r.cfg.Foods {
			if food.FoodType == customer.FoodType && food.FoodLevel == customer.FoodLevel {
				foods = append(foods, id)
			}
		}
		if len(foods) == 0 || customer.OrderQuantity <= 0 {
			return false
		}
		orders = append(orders, model.RestaurantOrder{Food: foods[rand.IntN(len(foods))], Remaining: uint32(customer.OrderQuantity)})
	}
	r.state.Orders = orders
	return true
}
func (r restaurantSession) openGrid(id uint32) bool {
	prior, ok := r.cfg.Bags[id]
	return ok && (prior == 0 || r.state.Completed[prior])
}
func (r restaurantSession) grid(id uint32) *proto.RestaurantGameGridInfo {
	return &proto.RestaurantGameGridInfo{Index: id, Food: r.state.Board[id], IsUnLock: r.openGrid(id)}
}
func (r restaurantSession) quest(id uint32) proto.QuestStatus {
	q := r.cfg.Quests[id]
	if q == nil {
		return 0
	}
	if r.state.Claimed[id] || q.IsRefresh && r.state.DailyClaims[id] {
		return 3
	}
	if q.NewRestaurantGameQuestType == 1 || (!q.IsRefresh && r.state.Completed[uint32(q.Param)]) || (q.IsRefresh && r.state.LastClear == r.state.Day) {
		return 2
	}
	return 1
}
func (r restaurantSession) view() *proto.RestaurantGameDungeonInfo {
	info := &proto.RestaurantGameDungeonInfo{DungeonId: r.state.Stage}
	for i, o := range r.state.Orders {
		info.CustomerList = append(info.CustomerList, &proto.RestaurantGameCustomerInfo{CustomerIndex: uint32(i + 1), Food: o.Food, Status: o.Remaining == 0})
	}
	for _, id := range slices.Sorted(maps.Keys(r.cfg.Quests)) {
		info.QuestionInfo = append(info.QuestionInfo, &proto.RestaurantGameQuestInfo{QuestId: id, Status: r.quest(id)})
	}
	return info
}
func (r restaurantSession) operate(req *proto.RestaurantGameOperateReq, rsp *proto.RestaurantGameOperateRsp) (int64, proto.StatusCode) {
	var balance int64
	var updated []uint32
	switch req.Type {
	case 1:
		pool := r.cfg.Pools[req.BuyPoolId]
		if req.BuyPoolId == 0 {
			ids := slices.Sorted(maps.Keys(r.cfg.Pools))
			pool = r.cfg.Pools[ids[0]]
		}
		if pool == nil {
			return 0, proto.StatusCode_StatusCode_CfgNotFound
		}
		var space uint32
		for _, id := range slices.Sorted(maps.Keys(r.cfg.Bags)) {
			if r.openGrid(id) && r.state.Board[id] == 0 {
				space = id
				break
			}
		}
		if space == 0 {
			return 0, proto.StatusCode_StatusCode_MinigameRestaurantGridFull
		}
		options := pool.RestaurantRandomPoolGroupInfo
		r.state.Board[space] = uint32(options[rand.IntN(len(options))].FoodId)
		// Match the posted craft price. Recycling still uses each food's range.
		balance = -10
		updated = []uint32{space}
	case 2, 3:
		if len(req.Grid) == 0 || len(req.Grid) > len(r.cfg.Bags) {
			return 0, proto.StatusCode_StatusCode_BadReq
		}
		seen := map[uint32]bool{}
		for _, id := range req.Grid {
			if seen[id] || !r.openGrid(id) {
				return 0, proto.StatusCode_StatusCode_MinigameRestaurantGridNotExist
			}
			if r.cfg.Foods[r.state.Board[id]] == nil {
				return 0, proto.StatusCode_StatusCode_MinigameRestaurantGridEmpty
			}
			seen[id] = true
		}
		result := uint32(0)
		if req.Type == 2 {
			if len(req.Grid) != 2 || r.state.Board[req.Grid[0]] != r.state.Board[req.Grid[1]] {
				return 0, proto.StatusCode_StatusCode_MinigameRestaurantMixErr
			}
			f := r.cfg.Foods[r.state.Board[req.Grid[0]]]
			result = uint32(f.SyntheticTarget)
			if r.cfg.Foods[result] == nil {
				return 0, proto.StatusCode_StatusCode_MinigameRestaurantFoodMaxLevel
			}
			if spec := uint32(f.SynthesisSpecialFoodID); r.cfg.Foods[spec] != nil {
				if rand.Uint32N(100) < r.state.SpecialWeight {
					result = spec
					r.state.SpecialWeight = model.GiftGlobalLimit("RestaurantGameBaseWeight", 10)
				} else {
					r.state.SpecialWeight = min(model.GiftGlobalLimit("RestaurantGameWeightLimit", 90), r.state.SpecialWeight+model.GiftGlobalLimit("RestaurantGameWeightNumber", 3))
				}
			}
		}
		for _, id := range req.Grid {
			if req.Type == 3 {
				f := r.cfg.Foods[r.state.Board[id]]
				balance += int64(f.RecyclingPriceMin + rand.Int32N(1+f.RecyclingPriceMax-f.RecyclingPriceMin))
			}
			delete(r.state.Board, id)
		}
		if result != 0 {
			r.state.Board[req.Grid[len(req.Grid)-1]] = result
		}
		updated = req.Grid
	default:
		return 0, proto.StatusCode_StatusCode_BadReq
	}
	for _, id := range updated {
		rsp.Grid = append(rsp.Grid, r.grid(id))
	}
	return balance, 1
}
func (r restaurantSession) eat(req *proto.RestaurantGameEatReq, rsp *proto.RestaurantGameEatRsp) proto.StatusCode {
	if req.CustomerIndex == 0 || uint64(req.CustomerIndex) > uint64(len(r.state.Orders)) {
		return proto.StatusCode_StatusCode_BadReq
	}
	order := &r.state.Orders[req.CustomerIndex-1]
	if order.Remaining == 0 {
		return proto.StatusCode_StatusCode_MinigameRestaurantCustomerFinish
	}
	if !r.openGrid(req.Grid) || r.state.Board[req.Grid] != order.Food {
		return proto.StatusCode_StatusCode_MinigameRestaurantFoodErr
	}
	delete(r.state.Board, req.Grid)
	order.Remaining--
	ready := true
	for _, o := range r.state.Orders {
		if o.Remaining > 0 {
			ready = false
			break
		}
	}
	rsp.Grid = append(rsp.Grid, r.grid(req.Grid))
	if ready {
		stage := r.state.Stage
		r.state.Completed[stage] = true
		for _, id := range slices.Sorted(maps.Keys(r.cfg.Bags)) {
			if r.cfg.Bags[id] == stage {
				rsp.Grid = append(rsp.Grid, r.grid(id))
			}
		}
		if r.cfg.Stages[stage].IsRefresh {
			r.state.LastClear = r.state.Day
		} else if next := r.cfg.Next[stage]; next != 0 {
			r.state.Stage = next
			if !r.newOrders() {
				return proto.StatusCode_StatusCode_CfgNotFound
			}
		}
	}
	rsp.CustomerIndex = req.CustomerIndex
	rsp.DungeonInfo = r.view()
	return 1
}

func (g *Game) RestaurantGame(s *model.Player, msg *alg.GameMsg) {
	// The four native requests use the activity ID on the same calendar.
	id := msg.Body.(interface{ GetActivityId() uint32 }).GetActivityId()
	var out pb.Message
	switch msg.Body.(type) {
	case *proto.RestaurantGameInfoReq:
		out = &proto.RestaurantGameInfoRsp{ActivityId: id}
	case *proto.RestaurantGameOperateReq:
		out = &proto.RestaurantGameOperateRsp{ActivityId: id}
	case *proto.RestaurantGameEatReq:
		out = &proto.RestaurantGameEatRsp{ActivityId: id}
	case *proto.RestaurantGameQuestRewardReq:
		out = &proto.RestaurantGameQuestRewardRsp{ActivityId: id}
	default:
		return
	}
	rolled := false
	g.exploreMutation(s, msg, out, func() ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		// The operating page and native mini-game send different identifiers.
		// Use the same stored game and one reward ledger for both routes.
		policyID := id
		if id == 5087 || id == 12003 {
			policyID = 5087
			id = 12003
		}
		catalog, _, active := activeActivity(policyID, 5)
		if !active || catalog.Restaurants[id] == nil {
			return nil, nil, proto.StatusCode_StatusCode_ModuleClose
		}
		cfg := catalog.Restaurants[id]
		return s.WorldRewardSnapshot(func(p *model.Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
			if p.Restaurant == nil {
				p.Restaurant = map[uint32]*model.RestaurantState{}
			}
			state := p.Restaurant[id]
			day := time.Now().In(time.FixedZone("UTC+8", 8*3600)).Add(-5 * time.Hour).Format("2006-01-02")
			fresh := state == nil
			if fresh {
				state = &model.RestaurantState{Stage: cfg.Root, Board: map[uint32]uint32{}, Completed: map[uint32]bool{}, Claimed: map[uint32]bool{}, SpecialWeight: model.GiftGlobalLimit("RestaurantGameBaseWeight", 10)}
				p.Restaurant[id] = state
			}
			r := restaurantSession{state, cfg}
			if cfg.Stages[state.Stage] == nil || state.Board == nil || state.Completed == nil || state.Claimed == nil {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			if state.Day != day {
				rolled = !fresh
				state.Day = day
				state.DailyClaims = map[uint32]bool{}
				if fresh || cfg.Stages[state.Stage].IsRefresh {
					if !r.newOrders() {
						return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
					}
				}
			}
			var costs map[uint32]int64
			var rewards []gdconf.ActivityReward
			switch req := msg.Body.(type) {
			case *proto.RestaurantGameInfoReq:
				rsp := out.(*proto.RestaurantGameInfoRsp)
				rsp.DungeonInfo = r.view()
				for _, idx := range slices.Sorted(maps.Keys(cfg.Bags)) {
					rsp.GridList = append(rsp.GridList, r.grid(idx))
				}
			case *proto.RestaurantGameEatReq:
				if status := r.eat(req, out.(*proto.RestaurantGameEatRsp)); status != 1 {
					return nil, nil, status
				}
			case *proto.RestaurantGameOperateReq:
				delta, status := r.operate(req, out.(*proto.RestaurantGameOperateRsp))
				if status != 1 {
					return nil, nil, status
				}
				if delta < 0 {
					costs = map[uint32]int64{cfg.Coin: -delta}
				} else if delta > 0 {
					rewards = []gdconf.ActivityReward{{ItemID: cfg.Coin, ItemNum: delta}}
				}
			case *proto.RestaurantGameQuestRewardReq:
				q := cfg.Quests[req.QuestId]
				if q == nil {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				if r.quest(req.QuestId) != 2 {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
				if q.IsRefresh {
					state.DailyClaims[req.QuestId] = true
				} else {
					state.Claimed[req.QuestId] = true
				}
				if q.GameCoin > 0 {
					rewards = append(rewards, gdconf.ActivityReward{ItemID: cfg.Coin, ItemNum: int64(q.GameCoin)})
				}
				if q.GameIntegral > 0 {
					rewards = append(rewards, gdconf.ActivityReward{ItemID: uint32(q.GameIntegralItem), ItemNum: int64(q.GameIntegral)})
				}
				out.(*proto.RestaurantGameQuestRewardRsp).Quest = &proto.RestaurantGameQuestInfo{QuestId: req.QuestId, Status: 3}
			}
			if len(costs) == 0 && len(rewards) == 0 {
				return nil, nil, 1
			}
			return p.ActivityTransaction(costs, rewards, nil)
		})
	}, func(items []*proto.ItemDetail, status proto.StatusCode) {
		if status != 1 {
			pb.Reset(out)
			rolled = false
		}
		switch rsp := out.(type) {
		case *proto.RestaurantGameInfoRsp:
			rsp.ActivityId = id
			rsp.Status = status
		case *proto.RestaurantGameEatRsp:
			rsp.ActivityId = id
			rsp.Status = status
		case *proto.RestaurantGameOperateRsp:
			rsp.ActivityId = id
			rsp.Status = status
			rsp.ItemDetails = items
		case *proto.RestaurantGameQuestRewardRsp:
			rsp.ActivityId = id
			rsp.Status = status
			rsp.ItemDetails = items
		}
	})
	if rolled {
		if state := s.Restaurant[id]; state != nil {
			cat := gdconf.GetActivityCatalog()
			g.send(s, 0, &proto.RestaurantGameDayNotice{Status: 1, ActivityId: id, DungeonInfo: (restaurantSession{state, cat.Restaurants[id]}).view()})
		}
	}
}
