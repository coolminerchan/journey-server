package model

import (
	"encoding/json"
	"errors"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"math"
	"math/rand/v2"
	"time"

	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

const (
	characterSSR = iota + 1
	characterSR
	posterSSR
	posterSR
	fashion
	desire
	furniture
	weaponSSR
	weaponSR
	dyeStuff
)

var (
	DefaultGachaInfo = func(gachaId uint32) *GachaInfo {
		return &GachaInfo{
			GachaId: gachaId,
		}
	}
	ssrPoolID       = int32(400)   // ssr 角色
	srPoolID        = int32(300)   // sr 角色
	ssrPosterPoolID = int32(200)   // ssr 海报
	srPosterPoolID  = int32(100)   // sr 海报
	dyeStuffPoolID  = int32(40000) // 染色剂
	furniturePoolID = int32(40001) // 家具
	srWeaponPoolID  = int32(40002) // 武器紫
	ssrWeaponPoolID = int32(40003) // 武器金
	fashionPoolID   = int32(40004) // 时装
)

type GachaModel struct {
	SpecialPity  map[string]*GachaTypeInfo             `json:"specialPity,omitempty"`
	GachaMap     map[uint32]*GachaInfo                 `json:"gachaMap,omitempty"`
	GachaTypeMap map[proto.EUIGachaType]*GachaTypeInfo `json:"gachaTypeMap,omitempty"`
}

type GachaInfo struct {
	WishEdited      bool    `json:"wishEdited,omitempty"`
	WishMisses      *uint32 `json:"wishMisses,omitempty"`
	FullPickClaimed bool    `json:"fullPickClaimed,omitempty"`
	GachaId         uint32  `json:"gachaId,omitempty"`        // 卡池id
	GachaTimes      uint32  `json:"gachaTimes,omitempty"`     // 已抽数
	OptionalItemId  uint32  `json:"optionalItemId,omitempty"` // 选择的保底物品
	ChoosePoolId    uint32  `json:"choosePoolId,omitempty"`
	ObservedInfo    []byte  `json:"observedInfo,omitempty"`
	LocalDraws      uint32  `json:"localDraws,omitempty"` // 自选的up
}

type GachaTypeInfo struct {
	LocalDraws       uint32 `json:"localDraws,omitempty"`
	SourceSeeded     bool   `json:"sourceSeeded,omitempty"`
	GuaranteeSSR     int32  `json:"guaranteeSSR,omitempty"`     // 距离上次ssr角色保底已抽数量
	GuaranteeSR      int32  `json:"guaranteeSR,omitempty"`      // 距离上次sr角色保底已抽数量
	GuaranteeFashion int32  `json:"guaranteeFashion,omitempty"` // 距离上次服装保底已抽数量
	GuaranteeDesire  int32  `json:"guaranteeDesire,omitempty"`  // 距离上次愿望保底已抽数量
}

func DefaultGachaModel() *GachaModel {
	return &GachaModel{}
}

func (s *Player) GetGachaModel() *GachaModel {
	if s.Gacha == nil {
		s.Gacha = DefaultGachaModel()
	}
	return s.Gacha
}

func (g *GachaModel) GetGachaMap() map[uint32]*GachaInfo {
	if g.GachaMap == nil {
		g.GachaMap = make(map[uint32]*GachaInfo)
	}
	return g.GachaMap
}

func (g *GachaModel) GetGachaTypeMap() map[proto.EUIGachaType]*GachaTypeInfo {
	if g.GachaTypeMap == nil {
		g.GachaTypeMap = make(map[proto.EUIGachaType]*GachaTypeInfo)
	}
	return g.GachaTypeMap
}

func (g *GachaModel) GetGachaInfo(id uint32) *GachaInfo {
	list := g.GetGachaMap()
	info, ok := list[id]
	if !ok {
		info = DefaultGachaInfo(id)
		list[id] = info
	}
	return info
}

func (g *GachaModel) GetGachaTypeInfo(t proto.EUIGachaType) *GachaTypeInfo {
	list := g.GetGachaTypeMap()
	info, ok := list[t]
	if !ok {
		info = &GachaTypeInfo{
			GuaranteeSSR: 0,
			GuaranteeSR:  0,
		}
		list[t] = info
	}
	return info
}

func (g *GachaInfo) GachaInfo() *proto.GachaInfo {
	conf := gdconf.GetGachaData(g.GachaId)
	var original proto.GachaInfo
	if len(g.ObservedInfo) > 0 {
		pb.Unmarshal(g.ObservedInfo, &original)
	}
	free := false
	if conf != nil {
		free = conf.Conf.IsFree
	}
	return &proto.GachaInfo{
		GachaId:        g.GachaId,
		GachaTimes:     g.GachaTimes,
		HasFullPick:    original.HasFullPick || g.FullPickClaimed,
		IsFree:         free,
		OptionalUpItem: g.OptionalItemId,
		OptionalValue:  0,
		Guarantee:      0,
		ChoosePoolId:   g.ChoosePoolId,
	}
}

type GachaCtx struct {
	featuredPoster int32
	player         *Player
	ItemTx         *ItemTransaction
	req            *proto.GachaReq
	conf           *gdconf.GachaData
	probability    *gdconf.GachaProbability
	gachaInfo      *GachaInfo
	typeInfo       *GachaTypeInfo
	gachaNum       int32
	records        []*db.OFGachaRecord
	ItemDetails    []*proto.ItemDetail
	requested      *gdconf.GachaData
	costID         uint32
	cost           int64
	pools          map[int32]*excel.GachaRewardPoolConfigure
}

type gachaError struct{ status proto.StatusCode }

func (e *gachaError) Error() string { return e.status.String() }
func GachaErrorStatus(err error) proto.StatusCode {
	var failure *gachaError
	if errors.As(err, &failure) {
		return failure.status
	}
	return proto.StatusCode_StatusCode_SysErr
}
func gachaFailure(status proto.StatusCode) error { return &gachaError{status: status} }

// 创建一个抽卡上下文
func (s *Player) NewGachaCtx(req *proto.GachaReq) (*GachaCtx, error) {
	if req == nil {
		return nil, gachaFailure(proto.StatusCode_StatusCode_BadReq)
	}
	requested := gdconf.GetGachaData(req.GachaId)
	if requested == nil || requested.Conf == nil {
		return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardPoolFail)
	}
	info := DefaultGachaInfo(req.GachaId)
	if s.Gacha != nil && s.Gacha.GachaMap[req.GachaId] != nil {
		info = s.Gacha.GachaMap[req.GachaId]
	}
	ctx := &GachaCtx{
		player:    s,
		req:       req,
		conf:      requested,
		requested: requested,
		gachaInfo: info,
	}
	if ctx.conf.IsOptional() {
		if !requested.AllowsChoice(info.ChoosePoolId) {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaOptional)
		}
		ctx.conf = gdconf.GetGachaData(ctx.gachaInfo.ChoosePoolId)
	}
	if ctx.conf == nil || ctx.conf.Conf == nil || ctx.conf.IsOptional() {
		return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardPoolFail)
	}
	ctx.probability = gdconf.GetGachaProbability(ctx.conf.Conf.NewUIGachaType)
	if ctx.conf.Conf.NewUIGachaType == 4 {
		policy := gdconf.GetGachaRewardPolicy()
		if policy == nil || !policy.Poster.Enabled {
			return nil, gachaFailure(proto.StatusCode_StatusCode_ModuleClose)
		}
		ctx.probability = &gdconf.GachaProbability{GuaranteeSSR: policy.Poster.Guarantee, ProbabilityPosterSSR: policy.Poster.SSR, ProbabilityPosterSR: policy.Poster.SR}
	}
	if ctx.conf.Conf.Method1ID == 2002 && ctx.probability != nil {
		copy := *ctx.probability
		copy.ProbabilitySSR, copy.ProbabilityPosterSSR = 80, 100
		ctx.probability = &copy
	}
	if ctx.probability == nil {
		return nil, gachaFailure(proto.StatusCode_StatusCode_GachaTypeNotExist)
	}
	ctx.pools = map[int32]*excel.GachaRewardPoolConfigure{
		400:   ctx.conf.CategoryPool(400, proto.EBagItemTag_EBagItemTag_Card, 4),
		300:   ctx.conf.CategoryPool(300, proto.EBagItemTag_EBagItemTag_Card, 3),
		200:   ctx.conf.CategoryPool(200, proto.EBagItemTag_EBagItemTag_Poster, 4),
		100:   ctx.conf.CategoryPool(100, proto.EBagItemTag_EBagItemTag_Poster, 3),
		40000: ctx.conf.CategoryPool(40000, proto.EBagItemTag_EBagItemTag_DyeStuff, -1),
		40001: ctx.conf.CategoryPool(40001, proto.EBagItemTag_EBagItemTag_Furniture, -1),
		40002: ctx.conf.CategoryPool(40002, proto.EBagItemTag_EBagItemTag_Weapon, 3),
		40003: ctx.conf.CategoryPool(40003, proto.EBagItemTag_EBagItemTag_Weapon, 4),
		40004: ctx.conf.CategoryPool(40004, proto.EBagItemTag_EBagItemTag_Fashion, -1),
	}
	var pools []int32
	switch proto.EUIGachaType(ctx.conf.Conf.NewUIGachaType) {
	case proto.EUIGachaType_EUIGachaType_New, proto.EUIGachaType_EUIGachaType_Default, proto.EUIGachaType_EUIGachaType_Limit:
		pools = []int32{ssrPoolID, srPoolID, ssrPosterPoolID, srPosterPoolID}
	case proto.EUIGachaType_EUIGachaType_Poster:
		if !ctx.bindFeaturedPoster() {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		pools = []int32{ssrPosterPoolID, srPosterPoolID}
	case proto.EUIGachaType_EUIGachaType_Fashion:
		pools = []int32{fashionPoolID, furniturePoolID, ssrWeaponPoolID, srWeaponPoolID, dyeStuffPoolID}
	default:
		return nil, gachaFailure(proto.StatusCode_StatusCode_GachaTypeNotExist)
	}
	if ctx.conf.Conf.Method1ID == 2001 {
		found := false
		for _, row := range ctx.pools[ssrPoolID].Items {
			if row.ItemID == 403001 {
				found = true
			}
		}
		if !found {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
	}
	for _, id := range pools {
		if len(ctx.pools[id].GetItems()) == 0 {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
	}
	if requested.IsOptional() && len(ctx.conf.BigPool.GetItems()) == 0 {
		return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
	}
	// The selected pool supplies rewards; the visible pool defines its price.
	if req.IsSingle {
		ctx.gachaNum = requested.Conf.Method1Count
		ctx.costID, ctx.cost = uint32(requested.Conf.ConsumeItem1ID), int64(requested.Conf.ConsumeItem1Num)
	} else {
		ctx.gachaNum = requested.Conf.Method2Count
		ctx.costID, ctx.cost = uint32(requested.Conf.ConsumeItem2ID), int64(requested.Conf.ConsumeItem2Num)
	}
	if ctx.gachaNum <= 0 || ctx.gachaNum > 100 || ctx.cost < 0 || ctx.cost > 0 && ctx.costID == 0 {
		return nil, gachaFailure(proto.StatusCode_StatusCode_BadReq)
	}
	if requested.Conf.MaxTimes > 0 && uint64(info.GachaTimes)+uint64(ctx.gachaNum) > uint64(requested.Conf.MaxTimes) {
		return nil, gachaFailure(proto.StatusCode_StatusCode_GachaNumMax)
	}
	if ctx.cost > 0 {
		var balance int64
		if s.Item != nil {
			if item := s.Item.GetItemBaseInfo(ctx.costID); item != nil {
				balance = item.Num
			}
		}
		if balance < ctx.cost {
			return nil, gachaFailure(proto.StatusCode_StatusCode_ItemNotEnough)
		}
	}
	return ctx, nil
}

// Stage inventory, characters and pity together. A bad reward, insufficient
// currency or history write failure must not leave a charged, empty draw.
func (c *GachaCtx) Run() error {
	return c.RunWithProgress(nil)
}

// The successful draw and its typed quest progress share the same snapshot;
// failed configuration or persistence publishes neither debits nor claims.
func (c *GachaCtx) RunWithProgress(progress func(*Player) proto.StatusCode) error {
	raw, err := json.Marshal(c.player)
	if err != nil {
		return err
	}
	shadow := Player{UserId: c.player.UserId, NickName: c.player.NickName, Created: c.player.Created}
	if err = json.Unmarshal(raw, &shadow); err != nil {
		return err
	}
	work := *c
	work.player = &shadow
	shadow.SeedCapturedGachaPity()
	work.gachaInfo = shadow.GetGachaModel().GetGachaInfo(c.req.GachaId)
	work.typeInfo = shadow.gachaPity(c.requested, c.conf)
	work.ItemTx, err = shadow.GetItemModel().Begin()
	if err != nil {
		return err
	}
	if c.cost > 0 {
		work.ItemTx.DelBaseItem(c.costID, c.cost)
	}
	work.ItemTx.Commit()
	if work.ItemTx.Error != nil {
		return gachaFailure(proto.StatusCode_StatusCode_ItemNotEnough)
	}
	work.records = make([]*db.OFGachaRecord, 0, c.gachaNum)
	work.ItemDetails = nil
	changed := []*AddItemCtx{}
	grant := func(id uint32, num int64) (*AddItemCtx, error) {
		if row := gdconf.GetItemConfigure(id); row != nil && proto.EBagItemTag(row.NewBagItemTag) == proto.EBagItemTag_EBagItemTag_Weapon && !allowedRewardWeapon(id) {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		if old := shadow.GetItemModel().GetItemBaseInfo(id); old != nil && old.Num > math.MaxInt64-num {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		item := shadow.addInventoryItem(id, num, true)
		if item == nil || item.EBagItemTag == nil {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		changed = append(changed, item)
		return item, nil
	}
	if err = work.draw(grant); err != nil {
		return err
	}
	// Preserve the pull count separately from the once-per-request story step.
	shadow.RecordActivityEvent(38, c.req.GachaId, uint64(len(work.ItemDetails)))
	if progress != nil {
		if status := progress(&shadow); status != 1 {
			return gachaFailure(status)
		}
	}
	snapshot, e := json.Marshal(&shadow)
	if e != nil {
		return e
	}
	if shadow.GameplayLevel != nil {
		err = db.CommitGameplayRewardSnapshot(c.player.UserId, snapshot, shadow.GameplayLevel.Level, shadow.GameplayLevel.Exp, work.records)
	} else {
		err = db.CommitRewardSnapshot(c.player.UserId, snapshot, work.records)
	}
	if err != nil {
		return err
	}
	// Publish final totals, including currency also awarded as a draw bonus.
	work.ItemTx.PackNotice.Items = nil
	shadow.SelectOwnedLifeTools()
	publishRecruitmentGear(work.ItemTx.PackNotice, c.player, &shadow, changed)
	if c.cost > 0 {
		work.ItemTx.PackNotice.Items = append(work.ItemTx.PackNotice.Items, shadow.Item.GetItemBaseInfo(c.costID).ItemDetail())
	}
	for _, item := range changed {
		work.ItemTx.PackNotice.Items = append(work.ItemTx.PackNotice.Items, item.EBagItemTag.ItemDetail())
	}
	publishActivityPlayer(c.player, &shadow)
	c.ItemTx, c.ItemDetails, c.records = work.ItemTx, work.ItemDetails, work.records
	return nil
}

func (c *GachaCtx) draw(grant func(uint32, int64) (*AddItemCtx, error)) error {
	// Include illustrations retained after a poster was consumed. Within a
	// multi-draw the first copy counts towards all subsequent pulls.
	ownedPosters := c.player.PosterIllustrationStates()
	for i := int32(1); i <= c.gachaNum; i++ {
		c.gachaInfo.GachaTimes++
		c.gachaInfo.LocalDraws++
		c.typeInfo.LocalDraws++
		itemId, itemType := c.getPool()
		if c.gachaInfo.GachaId == 4000 && c.gachaInfo.OptionalItemId != 0 && c.gachaInfo.OptionalItemId == uint32(itemId) {
			c.gachaInfo.WishMisses = new(uint32)
			c.typeInfo.GuaranteeDesire = 0
		}
		itemConf := gdconf.GetItemConfigure(uint32(itemId))
		if itemConf == nil {
			return gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		c.records = append(c.records, &db.OFGachaRecord{
			GachaId:   c.gachaInfo.GachaId,
			UserID:    c.player.UserId,
			ItemId:    uint32(itemId),
			GachaTime: time.Now().Unix(),
		})
		// 构造回复
		duplicates, err := c.duplicateDrawExtras(uint32(itemId), itemType, ownedPosters)
		if err != nil {
			return err
		}
		itemInfo, err := grant(uint32(itemId), 1)
		if err != nil {
			return err
		}
		itemDetail := itemInfo.AddItemDetail()

		itemDetail.ExtraQuality = uint32(itemConf.Quality)

		var bonus int64
		switch itemType {
		case characterSSR:
			bonus = 1500
		case characterSR:
			bonus = 500
		case posterSSR:
			bonus = 500
		case posterSR:
			bonus = 50
		}
		if bonus > 0 {
			extra, err := grant(107, bonus)
			if err != nil {
				return err
			}
			alg.AddList(&itemDetail.Extras, extra.AddItemDetail().MainItem)
		}
		// The reward panel expects a single 107 bonus in Extras. Duplicate
		// rewards are still committed and reported by the inventory notice.
		for _, reward := range duplicates {
			if _, err := grant(reward.id, reward.count); err != nil {
				return err
			}
		}
		alg.AddList(&c.ItemDetails, itemDetail)
	}
	return nil
}

func (c *GachaCtx) getPool() (int32, int) {
	switch proto.EUIGachaType(c.conf.Conf.NewUIGachaType) {
	case proto.EUIGachaType_EUIGachaType_New, // 新人
		proto.EUIGachaType_EUIGachaType_Default,                   // 普池
		proto.EUIGachaType_EUIGachaType_Limit,                     // 限时池
		proto.EUIGachaType_EUIGachaType_BeginnerOptionalCharacter: // 新手指定角色池
		c.typeInfo.GuaranteeSR++
		c.typeInfo.GuaranteeSSR++

		guaranteeSR := c.typeInfo.GuaranteeSR >= c.probability.GuaranteeSR
		guaranteeSSR := c.typeInfo.GuaranteeSSR >= c.probability.GuaranteeSSR
		if guaranteeSSR { // target tier follows the actual visible pool rule
			if c.conf.Conf.Method1ID == 2002 {
				return c.probabilityPosterSSR(), posterSSR
			}
			return c.probabilitySSR(true), characterSSR
		}
		if guaranteeSR || c.conf.Conf.Method1ID == 2002 && c.typeInfo.GuaranteeSSR == c.probability.GuaranteeSSR-1 && c.typeInfo.GuaranteeSR == c.probability.GuaranteeSR-1 { // avoid colliding with the next draw's poster hard pity
			return c.probabilitySR(true), characterSR
		}
		randNum := rand.Int32N(10000) + 1
		if randNum -= c.probability.ProbabilitySSR + c.probability.ProbabilitySSRUP; randNum <= 0 {
			return c.probabilitySSR(false), characterSSR
		}
		if randNum -= c.probability.ProbabilitySR; randNum <= 0 {
			return c.probabilitySR(false), characterSR
		}
		if randNum -= c.probability.ProbabilityPosterSSR; randNum <= 0 {
			return c.probabilityPosterSSR(), posterSSR
		}
		return c.probabilityPosterSR(), posterSR
	case proto.EUIGachaType_EUIGachaType_Poster:
		c.typeInfo.GuaranteeSSR++
		guaranteed := c.typeInfo.GuaranteeSSR >= c.probability.GuaranteeSSR
		if guaranteed || rand.Int32N(10000) < c.probability.ProbabilityPosterSSR {
			return c.featuredPosterSSR(guaranteed || rand.Int32N(2) == 0), posterSSR
		}
		return c.probabilityPosterSR(), posterSR
	case proto.EUIGachaType_EUIGachaType_Fashion: // 服装池
		if c.gachaInfo.GachaId == 4000 {
			if c.gachaInfo.OptionalItemId != 0 {
				count := c.player.fashionWishMisses(c.gachaInfo)
				c.gachaInfo.WishMisses = &count
				if count < math.MaxUint32 {
					(*c.gachaInfo.WishMisses)++
				}
			}
			c.typeInfo.GuaranteeDesire = int32(min(c.player.fashionWishMisses(c.gachaInfo), uint32(10000)))
		} else {
			c.typeInfo.GuaranteeDesire++
		}
		c.typeInfo.GuaranteeFashion++

		guaranteeFashion := c.typeInfo.GuaranteeFashion >= c.probability.GuaranteeFashion
		if guaranteeFashion {
			return c.probabilityFashion(true), fashion
		}
		randNum := rand.Int32N(10000) + 1
		wish := c.requested.AllowsWish(c.gachaInfo.OptionalItemId)
		if wish && randNum <= min(int32(10000), 500+(c.typeInfo.GuaranteeDesire-1)/10*500) {
			return c.probabilityDesire(), desire
		}
		if wish {
			randNum -= min(int32(10000), 500+(c.typeInfo.GuaranteeDesire-1)/10*500)
		}
		if randNum -= c.probability.ProbabilityFashion; randNum <= 0 {
			return c.probabilityFashion(false), fashion
		}
		if randNum -= c.probability.ProbabilityFurniture; randNum <= 0 {
			return c.probabilityFurniture(), furniture
		}
		if randNum -= c.probability.ProbabilityWeaponSSR; randNum <= 0 {
			return c.probabilityWeaponSSR(), weaponSSR
		}
		if randNum -= c.probability.ProbabilityWeaponSR; randNum <= 0 {
			return c.probabilityWeaponSR(), weaponSR
		}
		return c.probabilityDyeStuff(), dyeStuff
	case proto.EUIGachaType_EUIGachaType_BeginnerOptionalPoster: // 新手指定海报池

	}
	log.Game.Warnf("未知的卡池类型:%s", proto.EUIGachaType(c.conf.Conf.NewUIGachaType).String())
	return 0, 0
}

// 概率落在ssr角色上
func (c *GachaCtx) probabilitySSR(guaranteed bool) int32 {
	c.typeInfo.GuaranteeSR = 0
	var id int32
	if c.conf.Conf.Method1ID == 2001 {
		// StringGacha 2001: Tao is half of SSR outcomes, six other listed
		// characters share the other half. RewardPool 2001 supplies membership.
		const promoted = 403001
		if rand.Int32N(2) == 0 {
			id = promoted
		} else {
			others := []int32{}
			for _, row := range c.pools[ssrPoolID].Items {
				if row.ItemID != promoted {
					others = append(others, row.ItemID)
				}
			}
			if len(others) > 0 {
				id = others[rand.IntN(len(others))]
			}
		}
	}
	if id == 0 {
		if c.conf.BigPool != nil && len(c.conf.BigPool.Items) > 0 && c.conf.Conf.Method1ID != 2002 && (c.requested.IsOptional() || proto.EUIGachaType(c.conf.Conf.NewUIGachaType) == proto.EUIGachaType_EUIGachaType_Limit && (guaranteed || rand.Int32N(2) == 0)) {
			id = alg.RandUn(c.conf.BigPool.Items).GetItemID()
		} else {
			id = alg.RandUn(c.pools[ssrPoolID].Items).GetItemID()
		}
	}
	target := proto.EUIGachaType(c.conf.Conf.NewUIGachaType) != proto.EUIGachaType_EUIGachaType_Limit || c.requested.IsOptional()
	if c.conf.BigPool != nil {
		for _, row := range c.conf.BigPool.Items {
			if row.ItemID == id {
				target = true
			}
		}
	}
	if c.conf.Conf.Method1ID == 2002 {
		target = false
	}
	if target {
		c.typeInfo.GuaranteeSSR = 0
	}
	return id
}

// 概率落在sr角色上
func (c *GachaCtx) probabilitySR(up bool) int32 {
	c.typeInfo.GuaranteeSR = 0
	return alg.RandUn(c.pools[srPoolID].GetItems()).GetItemID()
}

// 概率落在ssr海报上
func (c *GachaCtx) probabilityPosterSSR() int32 {
	if c.conf.Conf.Method1ID == 2002 {
		c.typeInfo.GuaranteeSSR = 0
	}
	return alg.RandUn(c.pools[ssrPosterPoolID].GetItems()).GetItemID()
}

// 概率落在sr海报上
func (c *GachaCtx) probabilityPosterSR() int32 {
	return alg.RandUn(c.pools[srPosterPoolID].GetItems()).GetItemID()
}

// 概率落在服装上
func (c *GachaCtx) probabilityFashion(up bool) int32 {
	c.typeInfo.GuaranteeFashion = 0
	return alg.RandUn(c.pools[fashionPoolID].GetItems()).GetItemID()
}

// 概率落在家具上
func (c *GachaCtx) probabilityFurniture() int32 {
	return alg.RandUn(c.pools[furniturePoolID].GetItems()).GetItemID()
}

// 概率落在ssr武器上
func (c *GachaCtx) probabilityWeaponSSR() int32 {
	return alg.RandUn(c.pools[ssrWeaponPoolID].GetItems()).GetItemID()
}

// 概率落在sr武器上
func (c *GachaCtx) probabilityWeaponSR() int32 {
	return alg.RandUn(c.pools[srWeaponPoolID].GetItems()).GetItemID()
}

// 概率落在染色剂上
func (c *GachaCtx) probabilityDyeStuff() int32 {
	return alg.RandUn(c.pools[dyeStuffPoolID].GetItems()).GetItemID()
}

// 概率落在愿望上
func (c *GachaCtx) probabilityDesire() int32 {
	c.typeInfo.GuaranteeDesire = 0
	return int32(c.gachaInfo.OptionalItemId)
}

func allowedRewardWeapon(id uint32) bool { ok, _ := gdconf.WeaponRewardAllowed(id); return ok }

func (s *Player) gachaPity(requested, selected *gdconf.GachaData) *GachaTypeInfo {
	g := s.GetGachaModel()
	key := ""
	if requested.IsOptional() {
		key = fmt.Sprintf("optional:%d", requested.Conf.NewUIGachaType)
	} else if selected.Conf.Method1ID == 2002 {
		key = "default-poster"
	}
	if key == "" {
		return g.GetGachaTypeInfo(proto.EUIGachaType(selected.Conf.NewUIGachaType))
	}
	if g.SpecialPity == nil {
		g.SpecialPity = map[string]*GachaTypeInfo{}
	}
	if g.SpecialPity[key] == nil {
		g.SpecialPity[key] = &GachaTypeInfo{}
	}
	return g.SpecialPity[key]
}
func (s *Player) fashionWishMisses(row *GachaInfo) uint32 {
	if row.OptionalItemId == 0 {
		return 0
	}
	if row.WishMisses != nil {
		return *row.WishMisses
	}
	if row.LocalDraws > 0 && s.Gacha != nil {
		if pity := s.Gacha.GachaTypeMap[proto.EUIGachaType_EUIGachaType_Fashion]; pity != nil {
			return uint32(max(0, pity.GuaranteeDesire))
		}
	}
	var old proto.GachaInfo
	if len(row.ObservedInfo) > 0 && pb.Unmarshal(row.ObservedInfo, &old) == nil && old.OptionalUpItem == row.OptionalItemId {
		return old.OptionalValue
	}
	return 0
}
func (s *Player) GachaDisplay(id uint32) *proto.GachaInfo {
	row := DefaultGachaInfo(id)
	if s.Gacha != nil && s.Gacha.GachaMap[id] != nil {
		row = s.Gacha.GachaMap[id]
	}
	cfg := gdconf.GetGachaData(id)
	if cfg == nil {
		return &proto.GachaInfo{GachaId: id}
	}
	selected := cfg
	if cfg.IsOptional() {
		selected = gdconf.GetGachaData(row.ChoosePoolId)
	}
	out := row.GachaInfo()
	var pity *GachaTypeInfo
	if selected != nil && s.Gacha != nil {
		key := gachaSpecialKey(cfg, selected)
		if key != "" {
			pity = s.Gacha.SpecialPity[key]
		} else {
			pity = s.Gacha.GachaTypeMap[proto.EUIGachaType(selected.Conf.NewUIGachaType)]
		}
	}
	local := pity != nil && (pity.LocalDraws > 0 || !pity.SourceSeeded)
	if len(row.ObservedInfo) > 0 && row.LocalDraws == 0 && !local {
		var raw proto.GachaInfo
		if pb.Unmarshal(row.ObservedInfo, &raw) == nil {
			out = pb.Clone(&raw).(*proto.GachaInfo)
		}
	} else if selected != nil {
		threshold := gachaThreshold(selected)
		if threshold > 0 {
			var count int32
			if pity != nil {
				count = pity.GuaranteeSSR
				if selected.Conf.NewUIGachaType == 5 {
					count = pity.GuaranteeFashion
				}
			}
			out.Guarantee = uint32(max(0, threshold-count))
		}
	}
	out.HasFullPick = out.HasFullPick || row.FullPickClaimed
	out.ChoosePoolId = row.ChoosePoolId
	out.OptionalUpItem = row.OptionalItemId
	if id == 4000 {
		out.OptionalValue = s.fashionWishMisses(row)
	}
	return out
}
func gachaSpecialKey(requested, selected *gdconf.GachaData) string {
	if requested.IsOptional() {
		return fmt.Sprintf("optional:%d", requested.Conf.NewUIGachaType)
	}
	if selected.Conf.Method1ID == 2002 {
		return "default-poster"
	}
	return ""
}
func gachaThreshold(c *gdconf.GachaData) int32 {
	if c == nil {
		return 0
	}
	if c.Conf.NewUIGachaType == 4 {
		p := gdconf.GetGachaRewardPolicy()
		if p == nil || !p.Poster.Enabled {
			return 0
		}
		return p.Poster.Guarantee
	}
	p := gdconf.GetGachaProbability(c.Conf.NewUIGachaType)
	if p == nil {
		return 0
	}
	if c.Conf.NewUIGachaType == 5 {
		return p.GuaranteeFashion
	}
	return p.GuaranteeSSR
}

// The actual client labels Guarantee as remaining draws. A source may seed
// only an uninitialized, unambiguous family. Zero is unknown, not full pity.
func (s *Player) SeedCapturedGachaPity() {
	if s.Gacha == nil {
		return
	}
	type seed struct {
		requested, selected *gdconf.GachaData
		count               int32
		valid               bool
	}
	groups := map[string]seed{}
	for _, info := range s.Gacha.GachaMap {
		if len(info.ObservedInfo) == 0 || info.LocalDraws > 0 {
			continue
		}
		var raw proto.GachaInfo
		if pb.Unmarshal(info.ObservedInfo, &raw) != nil {
			return
		}
		req := gdconf.GetGachaData(info.GachaId)
		if req == nil {
			continue
		}
		sel := req
		if req.IsOptional() {
			sel = gdconf.GetGachaData(info.ChoosePoolId)
		}
		if sel == nil {
			continue
		}
		// Fashion's source guarantee can refer to wishlist state. No verified
		// remaining-counter contract was captured for that separate mechanism.
		if sel.Conf.NewUIGachaType == 5 {
			continue
		}
		threshold := gachaThreshold(sel)
		if threshold <= 0 || raw.Guarantee == 0 || raw.Guarantee > uint32(threshold) {
			continue
		}
		key := gachaSpecialKey(req, sel)
		if key == "" {
			key = fmt.Sprintf("type:%d", sel.Conf.NewUIGachaType)
		}
		count := threshold - int32(raw.Guarantee)
		old, exists := groups[key]
		if exists && old.count != count {
			old.valid = false
			groups[key] = old
		} else if !exists {
			groups[key] = seed{req, sel, count, true}
		}
	}
	for _, entry := range groups {
		if !entry.valid {
			continue
		}
		key := gachaSpecialKey(entry.requested, entry.selected)
		var previous *GachaTypeInfo
		if key != "" {
			previous = s.Gacha.SpecialPity[key]
		} else {
			previous = s.Gacha.GachaTypeMap[proto.EUIGachaType(entry.selected.Conf.NewUIGachaType)]
		}
		if previous != nil {
			continue
		}
		state := s.gachaPity(entry.requested, entry.selected)
		state.GuaranteeSSR = entry.count
		state.SourceSeeded = true
	}
}

func (s *Player) HydrateGameplayGacha() {
	if s.GameplayProgress == nil || len(s.GameplayProgress.GachaList) == 0 {
		return
	}
	var original proto.GachaListRsp
	if pb.Unmarshal(s.GameplayProgress.GachaList, &original) != nil || original.Status != 1 {
		return
	}
	g := s.GetGachaModel()
	for _, v := range original.Gachas {
		if v == nil || v.GachaId == 0 {
			continue
		}
		old := g.GetGachaMap()[v.GachaId]
		if old != nil && (old.WishEdited || old.LocalDraws > 0 || old.GachaTimes > 0 && len(old.ObservedInfo) == 0 || len(old.ObservedInfo) > 0 && old.GachaTimes > v.GachaTimes) {
			if v.HasFullPick {
				old.FullPickClaimed = true
			}
			continue
		}
		raw, _ := pb.Marshal(v)
		g.GetGachaMap()[v.GachaId] = &GachaInfo{FullPickClaimed: old != nil && old.GachaInfo().HasFullPick, GachaId: v.GachaId, GachaTimes: v.GachaTimes, OptionalItemId: v.OptionalUpItem, ChoosePoolId: v.ChoosePoolId, ObservedInfo: raw}
	}
}

// The selected edition binds one featured SSR. CategoryPool omits its
// BigPool by design. Eight older editions also list the featured item in
// the permanent pool. Exclude the second occurrence to keep an even split.
func (c *GachaCtx) bindFeaturedPoster() bool {
	rows := c.conf.BigPool.GetItems()
	poolID := c.conf.Conf.BigGuaranteePoolID
	if poolID <= 0 || len(rows) != 1 || c.conf.Pools[poolID] != c.conf.BigPool {
		return false
	}
	target := rows[0].GetItemID()
	item := gdconf.GetItemConfigure(uint32(target))
	poster := gdconf.GetPosterAllInfo(uint32(target))
	if target <= 0 || item == nil || item.Quality != 4 || proto.EBagItemTag(item.NewBagItemTag) != proto.EBagItemTag_EBagItemTag_Poster ||
		poster == nil || poster.PosterInfo == nil || poster.PosterIllustration == nil || !poster.PosterIllustration.IsShow {
		return false
	}
	fallback := c.conf.CategoryPool(-1, proto.EBagItemTag_EBagItemTag_Poster, 4)
	kept := fallback.Items[:0]
	for _, row := range fallback.Items {
		if row.GetItemID() != target {
			kept = append(kept, row)
		}
	}
	fallback.Items = kept
	c.pools[ssrPosterPoolID] = fallback
	c.featuredPoster = target
	return len(kept) != 0
}

// A non-featured SSR leaves the cumulative counter intact. The existing
// standalone poster rule controls the SSR rate and hard-pity threshold.
func (c *GachaCtx) featuredPosterSSR(featured bool) int32 {
	if featured {
		c.typeInfo.GuaranteeSSR = 0
		return c.featuredPoster
	}
	return c.probabilityPosterSSR()
}

type drawExtra struct {
	id    uint32
	count int64
}

// StringGacha 2000. Evaluate ownership before inserting the drawn item.
// The caller grants these items against the same shadow as the ticket
// debit, pull history, inventory and pity counter.
func (c *GachaCtx) duplicateDrawExtras(id uint32, kind int, owned map[uint32]proto.RewardStatus) ([]drawExtra, error) {
	switch kind {
	case posterSSR, posterSR:
		cfg := gdconf.GetPosterAllInfo(id)
		if cfg == nil || cfg.PosterInfo == nil || cfg.PosterInfo.IllustrationID <= 0 || cfg.PosterIllustration == nil || !cfg.PosterIllustration.IsShow {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		key := uint32(cfg.PosterInfo.IllustrationID)
		if _, duplicate := owned[key]; !duplicate {
			owned[key] = proto.RewardStatus_RewardStatus_NotReward
			return nil, nil
		}
		if kind == posterSSR {
			return []drawExtra{{111, 20}}, nil
		}
		return []drawExtra{{112, 15}}, nil
	case characterSSR, characterSR:
		character := c.player.GetCharacterModel().GetCharacterInfo(id)
		if character == nil {
			return nil, nil
		}
		dust, maxDust := int64(3), int64(12)
		if kind == characterSSR {
			dust, maxDust = 16, 40
		}
		if character.Star >= 5 {
			return []drawExtra{{111, maxDust}}, nil
		}
		star := gdconf.GetCharacterStar(id, character.Star+1)
		if star == nil || star.ItemID <= 0 {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		fragment := gdconf.GetItemConfigure(uint32(star.ItemID))
		if fragment == nil || proto.EBagItemTag(fragment.NewBagItemTag) != proto.EBagItemTag_EBagItemTag_Fragment {
			return nil, gachaFailure(proto.StatusCode_StatusCode_GachaCardRewardFail)
		}
		return []drawExtra{{111, dust}, {uint32(star.ItemID), 3}}, nil
	}
	return nil, nil
}
