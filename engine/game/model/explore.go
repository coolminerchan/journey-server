package model

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"time"
)

func exploreKey(id uint32, activity bool) string { return fmt.Sprintf("%t:%d", activity, id) }
func (s *Player) ExploreView(id uint32, activity bool) *proto.PlayerExploreInfo {
	if v := s.Explorations[exploreKey(id, activity)]; v != nil {
		return pb.Clone(v).(*proto.PlayerExploreInfo)
	}
	return &proto.PlayerExploreInfo{ExploreId: id}
}
func (s *Player) exploreRecord(id uint32, activity bool) *proto.PlayerExploreInfo {
	if s.Explorations == nil {
		s.Explorations = map[string]*proto.PlayerExploreInfo{}
	}
	k := exploreKey(id, activity)
	if s.Explorations[k] == nil {
		s.Explorations[k] = &proto.PlayerExploreInfo{ExploreId: id}
	}
	return s.Explorations[k]
}
func exploreDefinition(id uint32, activity bool, now time.Time) (gdconf.ExploreDefinition, bool) {
	c := gdconf.GetExploreCatalog()
	if c == nil {
		return gdconf.ExploreDefinition{}, false
	}
	r, ok := c.Areas[id]
	if activity {
		r, ok = c.Activities[id]
	}
	if !ok || r.NeedTime < 1 || r.NeedTime > 30*86400 || r.QuickNeedItemCount < 0 {
		return r, false
	}
	if activity {
		loc := time.FixedZone("CST", 8*3600)
		for _, bound := range []struct {
			raw   string
			start bool
		}{{r.StartTime, true}, {r.EndTime, false}} {
			if bound.raw == "" {
				continue
			}
			t, e := time.ParseInLocation("2006-01-02 15:04:05", bound.raw, loc)
			if e != nil || bound.start && now.Before(t) || !bound.start && now.After(t) {
				return r, false
			}
		}
	}
	return r, true
}
func exploreCandidates(r gdconf.ExploreDefinition, activity bool) []uint32 {
	rows := r.ExploreAreaItem
	if activity {
		rows = r.ExploreActivityItem
	}
	ids := []uint32{}
	for _, row := range rows {
		if row.RewarItemID == 0 || gdconf.GetItemConfigure(row.RewarItemID) == nil {
			return nil
		}
		if !slices.Contains(ids, row.RewarItemID) {
			ids = append(ids, row.RewarItemID)
		}
	}
	return ids
}

// A running investigation keeps the window in which it was accepted.
func (s *Player) runningExploreDefinition(id uint32, activity bool) (gdconf.ExploreDefinition, bool) {
	row := s.Explorations[exploreKey(id, activity)]
	if row == nil || row.StartTime <= 0 {
		return gdconf.ExploreDefinition{}, false
	}
	return exploreDefinition(id, activity, time.UnixMilli(row.StartTime))
}

func (s *Player) hasPendingActivity(id uint32, v *proto.PlayerExploreInfo) bool {
	if _, ok := s.runningExploreDefinition(id, true); ok {
		return true
	}
	if v.CollectReward || len(v.CollectItemId) == 0 {
		return false
	}
	ids := exploreCandidates(gdconf.GetExploreCatalog().Activities[id], true)
	for _, item := range ids {
		if !slices.Contains(v.CollectItemId, item) {
			return false
		}
	}
	return len(ids) > 0
}

func (s *Player) ExploreLists() (normal, activity []*proto.PlayerExploreInfo) {
	return s.ExploreListsAt(time.Now())
}

func (s *Player) ExploreListsAt(now time.Time) (normal, activity []*proto.PlayerExploreInfo) {
	c := gdconf.GetExploreCatalog()
	if c == nil {
		return
	}
	for id := range c.Areas {
		normal = append(normal, s.ExploreView(id, false))
	}
	for id := range c.Activities {
		v := s.ExploreView(id, true)
		_, open := exploreDefinition(id, true, now)
		if open || s.hasPendingActivity(id, v) {
			activity = append(activity, v)
		}
	}
	sort.Slice(normal, func(i, j int) bool { return normal[i].ExploreId < normal[j].ExploreId })
	sort.Slice(activity, func(i, j int) bool { return activity[i].ExploreId < activity[j].ExploreId })
	return
}
func (s *Player) ExploreStartAt(id uint32, activity bool, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	r, ok := exploreDefinition(id, activity, now)
	if !ok || len(exploreCandidates(r, activity)) == 0 {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		v := p.exploreRecord(id, activity)
		if v.StartTime != 0 || activity && r.MaxTimes > 0 && v.Times >= r.MaxTimes {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		level := uint32(1)
		if p.GameplayLevel != nil {
			level = p.GameplayLevel.Level
		} else if b, ok := db.GetGameBasic(p.UserId); ok {
			level = b.Level
		}
		if level < r.NeedPlayerLevel || r.NeedSceneID > 0 && !p.CanEnterScene(r.NeedSceneID) {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		if r.NeedItem > 0 {
			item := p.GetItemModel().GetItemBaseInfo(r.NeedItem)
			if item == nil || item.Num < r.NeedItemCount {
				return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
			}
		}
		limit := int64(1)
		if cfg := gdconf.GetGlobalConfigConfigure("Explore_ProcessIng_MaxCount"); cfg != nil && len(cfg.Values) == 1 {
			if n, e := strconv.ParseInt(cfg.Values[0], 10, 32); e == nil && n > 0 && n <= 100 {
				limit = n
			}
		}
		active := int64(0)
		for _, other := range p.Explorations {
			if other != nil && other.StartTime > 0 {
				active++
			}
		}
		if active >= limit {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		v.StartTime = now.UnixMilli()
		v.IsQuickFinish = false
		return nil, nil, proto.StatusCode_StatusCode_Ok
	})
}
func (s *Player) ExploreQuickAt(id uint32, activity bool, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	r, ok := s.runningExploreDefinition(id, activity)
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		v := p.exploreRecord(id, activity)
		remaining := v.StartTime + r.NeedTime*1000 - now.UnixMilli()
		if v.StartTime <= 0 || v.IsQuickFinish || remaining <= 0 || r.QuickNeedItem == 0 || r.QuickNeedItemCount <= 0 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		minutes := (remaining + 59999) / 60000
		if minutes > 1000000 || r.QuickNeedItemCount > 1000000 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		return p.ActivityTransaction(map[uint32]int64{r.QuickNeedItem: minutes * r.QuickNeedItemCount}, nil, func(p *Player) proto.StatusCode { p.exploreRecord(id, activity).IsQuickFinish = true; return 1 })
	})
}
func (s *Player) ExploreCancelAt(id uint32, activity bool, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	r, ok := s.runningExploreDefinition(id, activity)
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		v := p.exploreRecord(id, activity)
		if v.StartTime <= 0 || v.IsQuickFinish || now.UnixMilli() >= v.StartTime+r.NeedTime*1000 {
			return nil, nil, proto.StatusCode_StatusCode_BadReq
		}
		v.StartTime = 0
		v.IsQuickFinish = false
		return nil, nil, 1
	})
}

// Explore tables contain candidate item IDs but no quantities or probabilities.
// Normal expedition quantities use ExploreRewardPolicy. Activity-only rows
// retain their previous rule. The existing once-only collection bonus stays
// x1 per candidate and its persisted receipt is never reset by this upgrade.
func (s *Player) ExploreRewardAt(id uint32, activity, collection bool, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	r, ok := s.runningExploreDefinition(id, activity)
	if collection {
		r, ok = exploreDefinition(id, activity, now)
		if !ok && activity && gdconf.GetExploreCatalog() != nil {
			r, ok = gdconf.GetExploreCatalog().Activities[id]
		}
	}
	if !ok {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	ids := exploreCandidates(r, activity)
	if len(ids) == 0 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	return s.QuestRewardSnapshot(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		v := p.exploreRecord(id, activity)
		grants := []gdconf.ActivityReward{}
		selected := []uint32{}
		if collection {
			if v.CollectReward {
				return nil, nil, proto.StatusCode_StatusCode_AlreadyGotReward
			}
			for _, item := range ids {
				if !slices.Contains(v.CollectItemId, item) {
					return nil, nil, proto.StatusCode_StatusCode_BadReq
				}
				grants = append(grants, gdconf.ActivityReward{ItemID: item, ItemNum: 1})
			}
		} else {
			if v.StartTime <= 0 || !v.IsQuickFinish && now.UnixMilli() < v.StartTime+r.NeedTime*1000 || v.Times == ^uint32(0) {
				return nil, nil, proto.StatusCode_StatusCode_BadReq
			}
			if activity {
				selected = []uint32{ids[rand.IntN(len(ids))]}
				grants = append(grants, gdconf.ActivityReward{ItemID: selected[0], ItemNum: 1})
			} else {
				catalog := gdconf.GetExploreRewardCatalog()
				if catalog == nil {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				var valid bool
				grants, valid = rollExploreTier(catalog.Normal[id])
				if !valid {
					return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
				}
				for _, grant := range grants {
					selected = append(selected, grant.ItemID)
				}
			}
		}
		return p.ActivityTransaction(nil, grants, func(p *Player) proto.StatusCode {
			v := p.exploreRecord(id, activity)
			if collection {
				v.CollectReward = true
			} else {
				v.Times++
				v.StartTime = 0
				v.IsQuickFinish = false
				for _, item := range selected {
					if !slices.Contains(v.CollectItemId, item) {
						v.CollectItemId = append(v.CollectItemId, item)
					}
				}
				if !activity {
					p.discoverInterval(ids, now)
				}
			}
			return 1
		})
	})
}

func rollExploreTier(rule gdconf.ExploreRewardTier) ([]gdconf.ActivityReward, bool) {
	if rule.ID == 0 || rule.Pick < 1 || rule.Pick > 3 || rule.Pick > len(rule.Items) {
		return nil, false
	}
	choices := rand.Perm(len(rule.Items))
	out := make([]gdconf.ActivityReward, 0, rule.Pick)
	for _, index := range choices[:rule.Pick] {
		item := rule.Items[index]
		if item.Min < 1 || item.Max < item.Min || item.Max > 1000000 || gdconf.GetItemConfigure(item.ItemID) == nil {
			return nil, false
		}
		out = append(out, gdconf.ActivityReward{ItemID: item.ItemID, ItemNum: item.Min + rand.Int64N(item.Max-item.Min+1)})
	}
	return out, true
}
