package gdconf

import (
	"time"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

// Only unlimited character and poster reruns can share a banner. Preserve
// every other config field, including the artwork, prices and reward pools.
func rerunSignature(row *excel.GachaInfoConfigure) (string, bool) {
	kind := proto.EUIGachaType(row.NewUIGachaType)
	if kind != proto.EUIGachaType_EUIGachaType_Limit && kind != proto.EUIGachaType_EUIGachaType_Poster {
		return "", false
	}
	if row.IsFree || row.MaxTimes != 0 || row.OptionalPoolID != 0 || row.OptionalNum != 0 || len(row.CardPoolRange) > 0 {
		return "", false
	}
	key := pb.Clone(row).(*excel.GachaInfoConfigure)
	key.ID, key.Index = 0, 0
	key.OpeningTime, key.ClosingTime = "", ""
	raw, err := pb.MarshalOptions{Deterministic: true}.Marshal(key)
	return string(raw), err == nil
}

func (g *Gacha) indexBanners() {
	groups := make(map[string]int)
	for _, row := range g.all.GetInfo().GetDatas() {
		pool := g.GachaDatas[uint32(row.ID)]
		if key, eligible := rerunSignature(row); eligible {
			if i, found := groups[key]; found {
				g.banners[i] = append(g.banners[i], pool)
				continue
			}
			groups[key] = len(g.banners)
		}
		g.banners = append(g.banners, []*GachaData{pool})
	}
	for _, editions := range g.banners {
		if len(editions) < 2 {
			continue
		}
		ids := make([]uint32, 0, len(editions))
		for _, pool := range editions {
			ids = append(ids, uint32(pool.Conf.ID))
		}
		for _, pool := range editions {
			pool.rerunIDs = ids
		}
	}
}

func (g *Gacha) openBannersAt(now time.Time) []*GachaData {
	local := now.In(time.FixedZone("UTC+8", 8*60*60)).Format(time.DateTime)
	open := make([]*GachaData, 0, len(g.banners))
	catalog := GetActivityCatalog()
	var policy *ActivityPolicy
	if catalog != nil {
		policy = GetActivityPolicy()
	}
	preferred := g.promotedBanners(catalog, policy, now)
	for _, editions := range g.banners {
		var selected *GachaData
		var haveActive bool
		for _, pool := range editions {
			row := pool.Conf
			if !isOpenGachaAt(row, now) {
				continue
			}
			if preferred[row.ID] || linkedEdition(catalog, policy, pool, now) {
				selected = pool
				break
			}
			if selected == nil {
				selected = pool
			}
			// Prefer an edition whose dates are currently valid for the
			// client. When all are historical, keep the first open edition.
			if !haveActive && row.OpeningTime != "" && row.OpeningTime <= local && (row.ClosingTime == "" || local <= row.ClosingTime) {
				selected = pool
				haveActive = true
			}
		}
		if selected != nil {
			open = append(open, selected)
		}
	}
	return open
}
