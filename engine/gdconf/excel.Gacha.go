package gdconf

import (
	"sort"
	"time"

	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

/*
	big ssr 角色 1.00%
	400 ssr 角色 1.00%
	300 sr  角色 6.00%
	200 ssr 映像 0.8%
	100 sr  映像 92.2%
*/

type Gacha struct {
	all           *excel.AllGachaDatas
	GachaDatas    map[uint32]*GachaData
	OpenList      []*GachaData
	poolMap       map[int32]*excel.GachaPoolConfigure
	rewardPoolMap map[int32]*excel.GachaRewardPoolConfigure
}

type GachaData struct {
	Conf     *excel.GachaInfoConfigure
	Pools    map[int32]*excel.GachaRewardPoolConfigure
	BigPool  *excel.GachaRewardPoolConfigure
	WishPool *excel.GachaRewardPoolConfigure
}

func (g *GameConfig) loadGacha() {
	info := &Gacha{
		all:           new(excel.AllGachaDatas),
		GachaDatas:    make(map[uint32]*GachaData),
		OpenList:      make([]*GachaData, 0),
		poolMap:       make(map[int32]*excel.GachaPoolConfigure),
		rewardPoolMap: make(map[int32]*excel.GachaRewardPoolConfigure),
	}
	g.Excel.Gacha = info
	name := "Gacha.json"
	ReadJson(g.excelPath, name, &info.all)
	getGacha := func(gachaId uint32) *GachaData {
		data, ok := info.GachaDatas[gachaId]
		if !ok {
			data = &GachaData{
				Conf:    nil,
				Pools:   make(map[int32]*excel.GachaRewardPoolConfigure),
				BigPool: nil,
			}
			info.GachaDatas[gachaId] = data
		}
		return data
	}

	for _, conf := range info.all.GetPool().GetDatas() {
		info.poolMap[conf.ID] = conf
	}
	for _, conf := range info.all.GetRewardPool().GetDatas() {
		info.rewardPoolMap[conf.ID] = conf
	}

	for _, conf := range info.all.GetInfo().GetDatas() {
		data := getGacha(uint32(conf.ID))
		data.Conf = conf
		data.WishPool = info.rewardPoolMap[conf.OptionalPoolID]
		if isOpenGacha(conf) {
			alg.AddList(&info.OpenList, data)
		}
		if len(conf.CardPoolRange) == 0 { // 自选卡池
			data.BigPool = info.rewardPoolMap[conf.BigGuaranteePoolID]
			method, ok := info.poolMap[conf.Method1ID]
			if !ok {
				log.App.Errorf("请检查%s文件配置,卡池:%v缺少角色池:%v",
					name, conf.ID, conf.Method1ID)
				continue
			}
			for _, pool := range method.Items {
				poolInfo, okk := info.rewardPoolMap[pool.FreeGachaPoolID]
				if !okk {
					log.App.Warnf("请检查卡池Pool:%v,缺少奖励配置:%v",
						method.ID, pool.FreeGachaPoolID)
					continue
				}
				data.Pools[pool.FreeGachaPoolID] = poolInfo
			}
		} else {
			// 这里代表是自选卡池
		}
	}
}

func (c *GachaData) IsOptional() bool {
	if c == nil || c.Conf == nil {
		return false
	}
	kind := proto.EUIGachaType(c.Conf.NewUIGachaType)
	return kind == proto.EUIGachaType_EUIGachaType_BeginnerOptionalCharacter || kind == proto.EUIGachaType_EUIGachaType_BeginnerOptionalPoster ||
		kind >= proto.EUIGachaType_EUIGachaType_OptionalCharacter1 && kind <= proto.EUIGachaType_EUIGachaType_OptionalPoster10
}

func (c *GachaData) AllowsChoice(id uint32) bool {
	if !c.IsOptional() || id == 0 || id == uint32(c.Conf.ID) {
		return false
	}
	for _, allowed := range c.Conf.CardPoolRange {
		if uint32(allowed) == id {
			return true
		}
	}
	return false
}

func (c *GachaData) AllowsWish(id uint32) bool {
	if c == nil || c.Conf == nil || id == 0 {
		return false
	}
	if c.WishPool != nil {
		for _, item := range c.WishPool.Items {
			if item != nil && uint32(item.ItemID) == id {
				return true
			}
		}
	}
	for _, pool := range c.Pools {
		if pool == nil {
			continue
		}
		for _, item := range pool.Items {
			if item != nil && item.IsOptional && uint32(item.ItemID) == id {
				return true
			}
		}
	}
	return false
}

func GetAllGacha() *excel.AllGachaDatas {
	return cc.Excel.Gacha.all
}

func GetOpenGachas() []*GachaData {
	return cc.Excel.Gacha.OpenList
}

func isOpenGacha(g *excel.GachaInfoConfigure) bool {
	if proto.EUIGachaType(g.NewUIGachaType) != proto.EUIGachaType_EUIGachaType_Limit {
		return true
	}
	openTime, err := time.Parse("2006-01-02 15:04:05", g.OpeningTime)
	// closTime, err := time.Parse("2006-01-02 15:04:05", g.ClosingTime)
	if err != nil {
		return false
	}
	curTime := time.Now().In(time.FixedZone("UTC+8", 8*60*60))
	// return curTime.After(openTime) && curTime.Before(closTime)
	return curTime.After(openTime)
}

func GetGachaData(gachaId uint32) *GachaData {
	if cc == nil || cc.Excel == nil || cc.Excel.Gacha == nil {
		return nil
	}
	return cc.Excel.Gacha.GachaDatas[gachaId]
}

// IDs identify a table row, not a universal reward category. Variant pools
// legitimately replace 400/200 by 2001/210, while retaining identical semantics.
func (c *GachaData) CategoryPool(preferred int32, tag proto.EBagItemTag, quality int32) *excel.GachaRewardPoolConfigure {
	ids := make([]int, 0, len(c.Pools))
	for id := range c.Pools {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	out := &excel.GachaRewardPoolConfigure{ID: preferred}
	seen := map[int32]bool{}
	add := func(pool *excel.GachaRewardPoolConfigure) {
		if pool == nil {
			return
		}
		for _, row := range pool.Items {
			item := GetItemConfigure(uint32(row.ItemID))
			if item == nil || proto.EBagItemTag(item.NewBagItemTag) != tag || quality >= 0 && item.Quality != quality || seen[row.ItemID] {
				continue
			}
			if tag == proto.EBagItemTag_EBagItemTag_Weapon && !rewardWeaponAllowed(uint32(item.ID)) {
				continue
			}
			seen[row.ItemID] = true
			out.Items = append(out.Items, row)
		}
	}
	if pool := c.Pools[preferred]; pool != nil {
		add(pool)
		return out
	}
	for _, id := range ids {
		if c.BigPool != nil && int32(id) == c.BigPool.ID && len(c.Pools) > 4 {
			continue
		}
		add(c.Pools[int32(id)])
	}
	return out
}

func rewardWeaponAllowed(id uint32) bool { ok, _ := WeaponRewardAllowed(id); return ok }

// Current dated entries explicitly reuse the same self-named Method1ID row.
// Query that known legacy identity as well, never an optional selected subpool.
func GachaHistoryIDs(id uint32) []uint32 {
	out := []uint32{id}
	c := GetGachaData(id)
	if c == nil || c.IsOptional() || c.Conf.Method1ID <= 0 {
		return out
	}
	alias := uint32(c.Conf.Method1ID)
	other := GetGachaData(alias)
	if alias != id && other != nil && other.Conf.Method1ID == int32(alias) && other.Conf.NewUIGachaType == c.Conf.NewUIGachaType {
		out = append(out, alias)
	}
	return out
}
