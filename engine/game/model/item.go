package model

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"sort"
	"sync"
	"time"

	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/pkg/log"
	"gucooing/lolo/protocol/proto"
)

type ItemModel struct {
	TreasureMaps       map[uint32]*proto.TreasureInstance `json:"treasureMaps,omitempty"`
	transactionLock    sync.Mutex                         `json:"-"`                        // 事务锁
	InstanceIndex      uint32                             `json:"instanceIndex,omitempty"`  // 物品索引生成器
	ItemBaseInfo       map[uint32]*ItemBaseInfo           `json:"itemBaseInfo,omitempty"`   // 基础物品 徽章 伞
	ItemWeaponMap      map[uint32]*ItemWeaponInfo         `json:"itemWeaponMap,omitempty"`  // 武器
	ItemFashionMap     map[uint32]*ItemFashionInfo        `json:"itemFashionMap,omitempty"` // 服装
	ItemArmorMap       map[uint32]*ItemArmorInfo          `json:"itemArmorMap,omitempty"`   // 盔甲
	ItemPosterMap      map[uint32]*ItemPosterInfo         `json:"itemPosterMap,omitempty"`  // 海报
	ItemInscriptionMap map[uint32]*ItemInscriptionInfo    `json:"itemInscriptionMap,omitempty"`
	ItemPetInfoMap     map[uint32]*ItemPetInfo            `json:"itemPetInfoMap,omitempty"`   // 宠物
	ItemHeadMap        map[uint32]*ItemHeadInfo           `json:"itemHeadMap,omitempty"`      // 头像
	FurnitureItemMap   map[uint32]*FurnitureItemInfo      `json:"furnitureItemMap,omitempty"` // 已摆放家具信息
}

func DefaultItemModel() *ItemModel {
	return &ItemModel{}
}

func (s *Player) GetItemModel() *ItemModel {
	if s.Item == nil {
		s.Item = DefaultItemModel()
	}
	return s.Item
}

func (i *ItemModel) InitItem() {
	i.AddItemBase(gdconf.GetConstant().DefaultBadge, 1)
	i.AddItemBase(gdconf.GetConstant().DefaultUmbrellaId, 1)
}

func (i *ItemModel) NextInstanceIndex() uint32 {
	if i == nil {
		return 0
	}
	i.InstanceIndex++
	return i.InstanceIndex
}

func (s *Player) AllItemModel() {
	for _, conf := range gdconf.GetAllItemConfigure() {
		s.AddAllTypeItem(uint32(conf.ID), 99999999)
	}
}

type AddItemCtx struct {
	EBagItemTag
	Num int64
}

func (c *AddItemCtx) AddItemDetail() *proto.ItemDetail {
	item := c.EBagItemTag.ItemDetail()
	if item == nil {
		return nil
	}
	switch t := item.MainItem.Item.(type) {
	case *proto.ItemInfo_BaseItem:
		t.BaseItem.Num = c.Num
	}

	return item
}

func (s *Player) AddAllTypeItem(id uint32, num int64) *AddItemCtx {
	return s.addInventoryItem(id, num, false)
}

func (s *Player) addInventoryItem(id uint32, num int64, fromDraw bool) *AddItemCtx {
	i := s.GetItemModel()
	conf := gdconf.GetItemConfigure(id)
	if conf == nil {
		log.Game.Warnf("未知的物品类型ItemID:%v", id)
		return nil
	}
	ctx := &AddItemCtx{
		Num: num,
	}
	tag := proto.EBagItemTag(conf.NewBagItemTag)
	switch tag {
	case proto.EBagItemTag_EBagItemTag_Gift,
		proto.EBagItemTag_EBagItemTag_Fragment, // 角色碎片
		proto.EBagItemTag_EBagItemTag_Collection,
		proto.EBagItemTag_EBagItemTag_Material,
		proto.EBagItemTag_EBagItemTag_Food,
		proto.EBagItemTag_EBagItemTag_SpellCard,
		proto.EBagItemTag_EBagItemTag_Item,
		proto.EBagItemTag_EBagItemTag_Fish,
		proto.EBagItemTag_EBagItemTag_Recipe,
		proto.EBagItemTag_EBagItemTag_Baitbox,
		proto.EBagItemTag_EBagItemTag_Quest,
		proto.EBagItemTag_EBagItemTag_StrengthStone,
		proto.EBagItemTag_EBagItemTag_ExpBook,
		proto.EBagItemTag_EBagItemTag_UnlockAbilityItem,
		proto.EBagItemTag_EBagItemTag_CharacterBadge, // 角色纪念币
		proto.EBagItemTag_EBagItemTag_DyeStuff,
		proto.EBagItemTag_EBagItemTag_WorldLevel,
		proto.EBagItemTag_EBagItemTag_Agentia,
		proto.EBagItemTag_EBagItemTag_MoonStone,
		proto.EBagItemTag_EBagItemTag_Umbrella,
		proto.EBagItemTag_EBagItemTag_Vitality,
		proto.EBagItemTag_EBagItemTag_Badge,
		proto.EBagItemTag_EBagItemTag_Furniture,
		proto.EBagItemTag_EBagItemTag_Energy,
		proto.EBagItemTag_EBagItemTag_ShowWeapon,
		proto.EBagItemTag_EBagItemTag_ShowArmor,
		proto.EBagItemTag_EBagItemTag_TeleportKey,
		proto.EBagItemTag_EBagItemTag_WallPaper,
		proto.EBagItemTag_EBagItemTag_MoonCard,
		proto.EBagItemTag_EBagItemTag_PhoneCase,
		proto.EBagItemTag_EBagItemTag_Pendant,
		proto.EBagItemTag_EBagItemTag_AvatarFrame,
		proto.EBagItemTag_EBagItemTag_IntimacyGift,
		proto.EBagItemTag_EBagItemTag_MusicNote,
		proto.EBagItemTag_EBagItemTag_MonthlyCard,
		proto.EBagItemTag_EBagItemTag_BattlePassCard,
		proto.EBagItemTag_EBagItemTag_MonthlyGiftCard,
		proto.EBagItemTag_EBagItemTag_BattlePassGiftCard,
		proto.EBagItemTag_EBagItemTag_SeasonalMiniGamesItem,
		//EBagItemTag_Vehicle = 52; // 车
		proto.EBagItemTag_EBagItemTag_TreasureMap,
		proto.EBagItemTag_EBagItemTag_TreasureMapFrag,
		proto.EBagItemTag_EBagItemTag_Catcher,
		proto.EBagItemTag_EBagItemTag_PetGrid,       // 宠物捕捉器
		proto.EBagItemTag_EBagItemTag_PetMmaterials: // 宠物材料
		ctx.EBagItemTag = i.AddItemBase(id, num)
	case proto.EBagItemTag_EBagItemTag_Card: // 角色
		ctx.EBagItemTag = s.addCharacter(id, fromDraw)
	case proto.EBagItemTag_EBagItemTag_PlayerExp:
		next, accepted, valid := s.levelAfterRewards([]LifeBalance{{ID: id, Count: num, Tag: tag}})
		if !valid {
			return nil
		}
		ctx.Num = int64(accepted)
		ctx.EBagItemTag = i.AddItemBase(id, int64(accepted))
		if next != nil {
			s.GameplayLevel = next
		}
		if ctx.EBagItemTag != nil && next != nil && gdconf.GetGameplayPlayerLevel(next.Level+1) == nil {
			ctx.EBagItemTag.(*ItemBaseInfo).Num = 0
		}
	case proto.EBagItemTag_EBagItemTag_Currency:
		ctx.EBagItemTag = i.AddItemBase(id, num)
	case proto.EBagItemTag_EBagItemTag_Head:
		ctx.EBagItemTag = i.AddHead(id)
	case proto.EBagItemTag_EBagItemTag_UnlockItem:
		if gdconf.GetPlayerUnlockConfigure(conf.ID) == nil {
			return nil
		}
		ctx.EBagItemTag = i.AddItemBase(id, num)
	case proto.EBagItemTag_EBagItemTag_AbilityItem:
		if gdconf.GetPlayerAbilityConfigure(conf.ID) == nil {
			return nil
		}
		ctx.EBagItemTag = i.AddItemBase(uint32(conf.ID), num)
	case proto.EBagItemTag_EBagItemTag_Expression: // 表情
		ctx.EBagItemTag = s.GetChatModel().AddUnExpression(id)
	case proto.EBagItemTag_EBagItemTag_Weapon:
		ctx.EBagItemTag = s.addProgressWeapon(id)
	case proto.EBagItemTag_EBagItemTag_Fashion:
		ctx.EBagItemTag = i.AddItemFashion(id)
	case proto.EBagItemTag_EBagItemTag_Armor:
		ctx.EBagItemTag = i.AddItemArmor(id)
	case proto.EBagItemTag_EBagItemTag_Poster:
		ctx.EBagItemTag = i.AddItemPoster(id)
		if ctx.EBagItemTag != nil {
			s.RecordPosterUnlock(id)
		}
	case proto.EBagItemTag_EBagItemTag_Inscription:
		ctx.EBagItemTag = i.AddItemInscription(id)
	case proto.EBagItemTag_EBagItemTag_Pet:
		ctx.EBagItemTag = i.AddItemPet(id)
	default:
		log.Game.Warnf("未知的物品类型Type:%s", tag.String())
		return nil
	}
	// A nil factory pointer stored in an interface is not a valid item. Reject
	// it before callers serialize rewards; no empty success or panic is allowed.
	if ctx.EBagItemTag == nil || reflect.ValueOf(ctx.EBagItemTag).Kind() == reflect.Pointer && reflect.ValueOf(ctx.EBagItemTag).IsNil() {
		return nil
	}
	if num > 0 {
		s.RecordExhibit(id)
	}
	return ctx
}

type EBagItemTag interface {
	ItemDetail() *proto.ItemDetail
	SetPackType(packType proto.PackType)
}

type ItemBaseInfo struct {
	ItemId   uint32            `json:"itemId,omitempty"`
	Num      int64             `json:"num,omitempty"`
	ItemType proto.EBagItemTag `json:"itemType,omitempty"`
	PackType proto.PackType    `json:"packType,omitempty"`
}

func (i *ItemBaseInfo) SetPackType(packType proto.PackType) {
	i.PackType = packType
}

func (i *ItemModel) GetItemBaseMap() map[uint32]*ItemBaseInfo {
	if i == nil {
		return nil
	}
	if i.ItemBaseInfo == nil {
		i.ItemBaseInfo = make(map[uint32]*ItemBaseInfo)
	}
	return i.ItemBaseInfo
}

func (i *ItemModel) GetItemBaseInfo(itemId uint32) *ItemBaseInfo {
	list := i.GetItemBaseMap()
	info, ok := list[itemId]
	if !ok {
		return nil
	}
	return info
}

func (i *ItemModel) AddItemBase(itemId uint32, num int64) *ItemBaseInfo {
	conf := gdconf.GetItemConfigure(itemId)
	list := i.GetItemBaseMap()
	if conf == nil || list == nil {
		log.Game.Warnf("添加基础物品失败,数据异常或不存在ItemID:%v", itemId)
		return nil
	}
	info := list[itemId]
	if info == nil {
		info = &ItemBaseInfo{
			ItemId:   itemId,
			Num:      0,
			ItemType: proto.EBagItemTag(conf.NewBagItemTag),
			PackType: proto.PackType_PackType_Inventory,
		}
		list[itemId] = info
	}
	info.Num += num
	return info
}

func (i *ItemBaseInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  i.ItemId,
			ItemTag: i.ItemType,
			Item: &proto.ItemInfo_BaseItem{
				BaseItem: &proto.BaseItem{
					ItemId: i.ItemId,
					Num:    i.Num,
				},
			},
		},
		PackType: i.PackType,
	}
	return info
}

type ItemWeaponInfo struct {
	*ItemBaseInfo
	WeaponId         uint32                  `json:"weaponId,omitempty"`         // 武器id
	InstanceId       uint32                  `json:"instanceId,omitempty"`       // 索引id
	WeaponSystemType proto.EWeaponSystemType `json:"weaponSystemType,omitempty"` // 装备类型
	Attack           uint32                  `json:"attack,omitempty"`           // 攻击力
	DamageBalance    uint32                  `json:"damageBalance,omitempty"`    // 伤害平衡
	CriticalRatio    uint32                  `json:"criticalRatio,omitempty"`    // 临界比率
	RandomProperty   RandomPropertys         `json:"randomProperty,omitempty"`   // 随机属性
	WearerId         uint32                  `json:"wearerId,omitempty"`         // 装备者id
	WearerIndex      uint32                  `json:"wearerIndex,omitempty"`      // 装备格索引
	Level            uint32                  `json:"level,omitempty"`            // 等级
	StrengthLevel    uint32                  `json:"strengthLevel,omitempty"`    // 强度等级
	StrengthExp      uint32                  `json:"strengthExp,omitempty"`      // 强度经验
	Star             uint32                  `json:"star,omitempty"`             // 星数
	Inscription1     uint32                  `json:"inscription1,omitempty"`     // 铭文1
	Durability       uint32                  `json:"durability,omitempty"`       // 耐用性
	PropertyIndex    uint32                  `json:"propertyIndex,omitempty"`    // ?指数
	IsLock           bool                    `json:"isLock,omitempty"`           // 是否锁
}

type RandomPropertys []*RandomProperty

func (rs *RandomPropertys) RandomPropertys() []*proto.RandomProperty {
	list := make([]*proto.RandomProperty, 0, len(*rs))
	for _, v := range *rs {
		list = append(list, &proto.RandomProperty{
			PropertyType: v.PropertyType,
			Value:        v.Value,
		})
	}
	return list
}

type RandomProperty struct {
	PropertyType proto.EPropertyType // 类型
	Value        uint32              // 值
}

func (i *ItemModel) GetItemWeaponMap() map[uint32]*ItemWeaponInfo {
	if i == nil {
		return nil
	}
	if i.ItemWeaponMap == nil {
		i.ItemWeaponMap = make(map[uint32]*ItemWeaponInfo)
	}
	return i.ItemWeaponMap
}

func (i *ItemModel) GetItemWeaponInfo(instanceId uint32) *ItemWeaponInfo {
	list := i.GetItemWeaponMap()
	return list[instanceId]
}

func (i *ItemModel) AddItemWeapon(weaponId uint32) *ItemWeaponInfo {
	// Preserve the established full-mode loadout if this template supports
	// it. Single-band equipment has no tenth group.
	index := uint32(1)
	if cfg := gdconf.GetWeaponAllInfo(weaponId); cfg != nil && cfg.PropertyGroup[10] != nil {
		index = 10
	}
	return i.storeNewWeapon(GenItemWeaponInfo(weaponId, index))
}

// First-time character equipment and generic activity items have no
// explicit reward level. Do not assign endgame gear to a new profile just
// because all map entrances are open.
// Explicitly levelled drops and loaded inventory never enter this route.
func (s *Player) addProgressWeapon(id uint32) *ItemWeaponInfo {
	bag := s.GetItemModel()
	level := s.CurrentLevel(1)
	if FullAccess() && level >= 50 {
		return bag.AddItemWeapon(id)
	}
	return bag.storeNewWeapon(GenItemWeaponInfoAtCap(id, max(1, min(100, level))))
}

func (i *ItemModel) storeNewWeapon(info *ItemWeaponInfo) *ItemWeaponInfo {
	list := i.GetItemWeaponMap()
	if info == nil || list == nil {
		return nil
	}
	instanceId := i.NextInstanceIndex()
	info.InstanceId = instanceId
	list[instanceId] = info

	return info
}

func GenItemWeaponInfo(weaponId, propertyIndex uint32) *ItemWeaponInfo {
	return genItemWeaponInfo(weaponId, propertyIndex, 0)
}

// The native client treats these as normalized 0..100 rolls. Preserved raw
// instances use 1..100; use that observed range with a local uniform sampler.
// This is not a claim about the official server's probability distribution.
func newEquipmentRoll() uint32 { return alg.RandUint32(1, 101) }

// Used for new local rewards only. Fixed rewards retain their own property
// selection; imported, owned and already staged instances are never upgraded.
func GenItemWeaponInfoAtCap(weaponId, cap uint32) *ItemWeaponInfo {
	conf := gdconf.GetWeaponAllInfo(weaponId)
	if conf == nil || conf.WeaponInfo == nil || cap == 0 {
		return nil
	}
	var index uint32
	var highest int32 = -1
	for i, group := range conf.PropertyGroup {
		if group == nil || group.MinLevel < 1 || group.MaxLevel < group.MinLevel || uint32(group.MinLevel) > cap {
			continue
		}
		if group.MinLevel > highest || group.MinLevel == highest && (index == 0 || i < index) {
			index, highest = i, group.MinLevel
		}
	}
	if index == 0 {
		return nil
	}
	return genItemWeaponInfo(weaponId, index, cap)
}

func genItemWeaponInfo(weaponId, propertyIndex, cap uint32) *ItemWeaponInfo {
	conf := gdconf.GetWeaponAllInfo(weaponId)
	if conf == nil || conf.WeaponInfo == nil {
		log.Game.Warnf("生成Weapon失败,数据异常或不存在WeaponId:%v", weaponId)
		return nil
	}
	propertyInfo, ok := conf.PropertyGroup[propertyIndex]
	if !ok || propertyInfo == nil {
		log.Game.Warnf("生成Weapon失败,参数组不存在WeaponId:%v PropertyIndex:%v", weaponId, propertyIndex)
		return nil
	}
	if propertyInfo.MinLevel < 1 || propertyInfo.MaxLevel < propertyInfo.MinLevel {
		return nil
	}
	minLevel, maxLevel := uint32(propertyInfo.MinLevel), uint32(propertyInfo.MaxLevel)
	if cap > 0 {
		maxLevel = min(maxLevel, cap)
	}
	if maxLevel < minLevel {
		return nil
	}

	info := &ItemWeaponInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemType: proto.EBagItemTag_EBagItemTag_Weapon,
			PackType: proto.PackType_PackType_Inventory,
			ItemId:   uint32(conf.WeaponInfo.GetItemID()),
		},
		WeaponId:         conf.WeaponId,
		InstanceId:       0,
		WeaponSystemType: proto.EWeaponSystemType(conf.WeaponInfo.NewWeaponSystemType),
		// These protocol fields are normalized rolls, not absolute stats. The
		// client interpolates the configured base at Level, then applies
		// MinFloatValue + roll/100 * (MaxFloatValue-MinFloatValue).
		Attack:         newEquipmentRoll(),
		DamageBalance:  newEquipmentRoll(),
		CriticalRatio:  newEquipmentRoll(),
		RandomProperty: make([]*RandomProperty, 0),
		WearerId:       0,
		WearerIndex:    0,
		Level:          alg.RandUint32(minLevel, maxLevel+1),
		StrengthLevel:  0,             // 强度等级
		StrengthExp:    0,             // 强度经验
		Star:           1,             // 星
		Inscription1:   0,             //
		Durability:     0,             // 磨损度
		PropertyIndex:  propertyIndex, // 参数序号
		IsLock:         false,
	}
	if c := gdconf.GetArchaeology(); conf.WeaponInfo.NewWeaponType == 18 || (c != nil && c.Shovels[weaponId] > 0) {
		info.Durability = uint32(max(0, conf.WeaponInfo.Durability))
	}
	// 随机属性附加
	tempPropertyType := make(map[int32]struct{})
	addRandomProperty := func(id int32) {
		if id == 0 {
			return
		}
		randomConf := gdconf.GetWeaponRandomPropertyConfigure(id)
		if randomConf == nil || len(randomConf.WeaponRandomPropertyGroupInfo) == 0 {
			return
		}
		// Roll among the remaining valid properties. Rolling first and
		// discarding repeats silently lost up to two configured affixes.
		choices := make([]int32, 0, len(randomConf.WeaponRandomPropertyGroupInfo))
		for _, candidate := range randomConf.WeaponRandomPropertyGroupInfo {
			if candidate == nil {
				continue
			}
			if _, used := tempPropertyType[candidate.NewPropertyType]; used {
				continue
			}
			values := gdconf.GetWeaponRandomValueConfigure(candidate.RandomValueID)
			if values == nil {
				continue
			}
			for _, band := range values.GetWeaponRandomGroupInfo() {
				if band != nil && band.MinLevel <= float32(info.Level) && float32(info.Level) <= band.MaxLevel {
					choices = append(choices, candidate.NewPropertyType)
					break
				}
			}
		}
		if len(choices) == 0 {
			return
		}
		kind := choices[rand.IntN(len(choices))]
		tempPropertyType[kind] = struct{}{}
		info.RandomProperty = append(info.RandomProperty, &RandomProperty{
			PropertyType: proto.EPropertyType(kind),
			Value:        newEquipmentRoll(),
		})
	}
	addRandomProperty(propertyInfo.RandomProperty1ID)
	addRandomProperty(propertyInfo.RandomProperty2ID)
	addRandomProperty(propertyInfo.RandomProperty3ID)
	addRandomProperty(propertyInfo.RandomProperty4ID)

	return info
}

func (i *ItemWeaponInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  i.ItemId,
			ItemTag: i.ItemType,
			Item: &proto.ItemInfo_Weapon{
				Weapon: i.WeaponInstance(),
			},
		},
		PackType: i.PackType,
	}
	return info
}

func (i *ItemWeaponInfo) SetWearerId(id, index uint32) {
	i.WearerId = id
	i.WearerIndex = index
}

func (i *ItemWeaponInfo) WeaponInstance() *proto.WeaponInstance {
	info := &proto.WeaponInstance{
		WeaponId:       i.WeaponId,
		InstanceId:     i.InstanceId,
		Attack:         i.Attack,
		DamageBalance:  i.DamageBalance,
		CriticalRatio:  i.CriticalRatio,
		RandomProperty: i.RandomProperty.RandomPropertys(),
		WearerId:       i.WearerId,
		Level:          i.Level,
		StrengthLevel:  i.StrengthLevel,
		StrengthExp:    i.StrengthExp,
		Star:           i.Star,
		Inscription1:   i.Inscription1,
		Durability:     i.Durability,
		PropertyIndex:  i.PropertyIndex,
		IsLock:         i.IsLock,
	}

	return info
}

type ItemFashionInfo struct {
	*ItemBaseInfo
	OutfitId   uint32                      `json:"outfitId,omitempty"`
	DyeSchemes map[uint32]*OutfitDyeScheme `json:"dyeSchemes,omitempty"`
}

type OutfitDyeScheme struct {
	SchemeIndex uint32 `json:"schemeIndex,omitempty"`
	IsUnLock    bool   `json:"isUnLock,omitempty"`
	Colors      Colors `json:"colors,omitempty"`
}

func (o *OutfitDyeScheme) GetUnlocked() bool { return o != nil && o.IsUnLock }

func (o *OutfitDyeScheme) OutfitDyeScheme() *proto.OutfitDyeScheme {
	info := &proto.OutfitDyeScheme{
		SchemeIndex: o.SchemeIndex,
		Colors:      o.Colors.PosColor(),
		IsUnLock:    o.IsUnLock,
	}
	return info
}

type Colors []*PosColor

type PosColor struct {
	Pos   uint32 `json:"pos,omitempty"`
	Red   uint32 `json:"red,omitempty"`
	Green uint32 `json:"green,omitempty"`
	Blue  uint32 `json:"blue,omitempty"`
}

func (is Colors) PosColor() []*proto.PosColor {
	list := make([]*proto.PosColor, 0)
	for _, i := range is {
		alg.AddList(&list, &proto.PosColor{
			Pos:   i.Pos,
			Red:   i.Red,
			Green: i.Green,
			Blue:  i.Blue,
		})
	}
	return list
}

func (i *ItemModel) GetItemFashionMap() map[uint32]*ItemFashionInfo {
	if i == nil {
		return nil
	}
	if i.ItemFashionMap == nil {
		i.ItemFashionMap = make(map[uint32]*ItemFashionInfo)
	}
	return i.ItemFashionMap
}

func (i *ItemModel) GetItemFashionInfo(id uint32) *ItemFashionInfo {
	list := i.GetItemFashionMap()
	info, ok := list[id]
	if !ok {
		return nil
	}
	return info
}

func (i *ItemModel) AddItemFashion(fashionId uint32) *ItemFashionInfo {
	conf := gdconf.GetFashionAllInfo(fashionId)
	list := i.GetItemFashionMap()
	if conf == nil || list == nil {
		log.Game.Warnf("添加Fashion失败,数据异常或不存在FashionID:%v", fashionId)
		return nil
	}
	info, ok := list[conf.FashionId]
	if !ok {
		info = newItemFashionInfo(conf)
		list[conf.FashionId] = info
	}
	return info
}

func newItemFashionInfo(conf *gdconf.FashionAllInfo) *ItemFashionInfo {
	return NewWardrobeStock(conf.FashionId)
}

func NewWardrobeStock(id uint32) *ItemFashionInfo {
	info := &ItemFashionInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemId:   id,
			Num:      1,
			ItemType: proto.EBagItemTag_EBagItemTag_Fashion,
			PackType: proto.PackType_PackType_Inventory,
		},
		OutfitId:   id,
		DyeSchemes: make(map[uint32]*OutfitDyeScheme),
	}
	info.DyeSchemes[0] = &OutfitDyeScheme{
		SchemeIndex: 0,
		IsUnLock:    true,
		Colors:      make(Colors, 0),
	}
	return info
}

func (f *ItemFashionInfo) GetDyeScheme(index uint32) *OutfitDyeScheme {
	info, ok := f.DyeSchemes[index]
	if !ok {
		return nil
	}
	return info
}

func (f *ItemFashionInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  f.ItemId,
			ItemTag: f.ItemType,
			Item: &proto.ItemInfo_Outfit{
				Outfit: &proto.Outfit{
					OutfitId: f.OutfitId,
					DyeSchemes: func() []*proto.OutfitDyeScheme {
						list := make([]*proto.OutfitDyeScheme, 0)
						for _, d := range f.DyeSchemes {
							if d != nil {
								alg.AddList(&list, d.OutfitDyeScheme())
							}
						}
						sort.Slice(list, func(i, j int) bool { return list[i].GetSchemeIndex() < list[j].GetSchemeIndex() })
						return list
					}(),
				},
			},
		},
		PackType: f.PackType,
	}
	return info
}

type ItemArmorInfo struct {
	*ItemBaseInfo
	WeaponSystemType proto.EWeaponSystemType `json:"weaponSystemType,omitempty"` //  装备类型
	ArmorId          uint32                  `json:"armorId,omitempty"`
	Star             uint32                  `json:"star,omitempty"`
	InstanceId       uint32                  `json:"instanceId,omitempty"`
	MainPropertyType proto.EPropertyType     `json:"mainPropertyType,omitempty"`
	MainPropertyVal  uint32                  `json:"mainPropertyVal,omitempty"`
	RandomProperty   RandomPropertys         `json:"randomProperty,omitempty"`
	WearerId         uint32                  `json:"wearerId,omitempty"`
	WearerIndex      uint32                  `json:"wearerIndex,omitempty"`
	Level            uint32                  `json:"level,omitempty"`
	StrengthLevel    uint32                  `json:"strengthLevel,omitempty"`
	StrengthExp      uint32                  `json:"strengthExp,omitempty"`
	PropertyIndex    uint32                  `json:"propertyIndex,omitempty"`
	IsLock           bool                    `json:"isLock,omitempty"`
}

func (i *ItemModel) GetItemArmorMap() map[uint32]*ItemArmorInfo {
	if i == nil {
		return nil
	}
	if i.ItemArmorMap == nil {
		i.ItemArmorMap = make(map[uint32]*ItemArmorInfo)
	}
	return i.ItemArmorMap
}

func (i *ItemModel) GetItemArmorInfo(instanceId uint32) *ItemArmorInfo {
	list := i.GetItemArmorMap()
	info, ok := list[instanceId]
	if !ok {
		return nil
	}
	return info
}

func (i *ItemModel) AddItemArmor(armorId uint32) *ItemArmorInfo {
	info := GenItemArmorInfoAtCap(armorId, 1)
	if info == nil {
		return nil
	}
	info.InstanceId = i.NextInstanceIndex()
	i.GetItemArmorMap()[info.InstanceId] = info
	return info
}

func GenItemArmorInfoAtCap(armorId, cap uint32) *ItemArmorInfo {
	conf := gdconf.GetArmorAllInfo(armorId)
	if conf == nil || conf.ArmorInfo == nil || gdconf.GetItemConfigure(armorId) == nil || cap == 0 {
		log.Game.Warnf("添加Armor失败,数据异常或不存在ArmorId:%v", armorId)
		return nil
	}
	property := gdconf.GetArmorDropProperty(armorId, cap)
	if property == nil || property.MinLevel < 0 || property.MaxLevel < property.MinLevel {
		return nil
	}
	minLevel, maxLevel := max(uint32(property.MinLevel), 1), min(uint32(property.MaxLevel), cap)
	if maxLevel < minLevel {
		return nil
	}
	info := &ItemArmorInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemId:   uint32(conf.ArmorInfo.GetItemID()),
			ItemType: proto.EBagItemTag_EBagItemTag_Armor,
			PackType: proto.PackType_PackType_Inventory,
		},
		WeaponSystemType: proto.EWeaponSystemType(conf.ArmorInfo.NewWeaponSystemType),
		ArmorId:          conf.ArmorId,
		Star:             0,
		InstanceId:       0,
		MainPropertyType: 0,
		MainPropertyVal:  0,
		RandomProperty:   make([]*RandomProperty, 0),
		WearerId:         0,
		Level:            alg.RandUint32(minLevel, maxLevel+1),
		StrengthLevel:    0,
		StrengthExp:      0,
		PropertyIndex:    1,
		IsLock:           false,
	}
	info.PropertyIndex = uint32(property.ArmorLevel)
	// Preserve the existing local ExtHp selection. The wire carries a roll;
	// the client derives actual HP from the configured level and float range.
	info.MainPropertyType = proto.EPropertyType_EPropertyType_ExtHp
	info.MainPropertyVal = newEquipmentRoll()
	info.Star = uint32(gdconf.GetItemConfigure(armorId).Quality) + 1
	return info
}

func (a *ItemArmorInfo) SetWearer(wearerId, wearerIndex uint32) {
	a.WearerId = wearerId
	a.WearerIndex = wearerIndex
}

func (a *ItemArmorInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  a.ItemId,
			ItemTag: a.ItemType,
			Item: &proto.ItemInfo_Armor{
				Armor: a.ArmorInstance(),
			},
		},
		PackType: a.PackType,
	}
	return info
}

func (a *ItemArmorInfo) ArmorInstance() *proto.ArmorInstance {
	info := &proto.ArmorInstance{
		ArmorId:          a.ArmorId,
		InstanceId:       a.InstanceId,
		MainPropertyType: a.MainPropertyType,
		MainPropertyVal:  a.MainPropertyVal,
		RandomProperty:   a.RandomProperty.RandomPropertys(),
		WearerId:         a.WearerId,
		Level:            a.Level,
		StrengthLevel:    a.StrengthLevel,
		StrengthExp:      a.StrengthExp,
		PropertyIndex:    a.PropertyIndex,
		IsLock:           a.IsLock,
	}

	return info
}

func (a *ItemArmorInfo) BaseArmor() *proto.BaseArmor {
	if a == nil {
		return nil
	}
	return &proto.BaseArmor{
		ArmorId:   a.ArmorId,
		ArmorStar: a.Star,
	}
}

type ItemPosterInfo struct {
	*ItemBaseInfo
	PosterId    uint32 `json:"posterId,omitempty"`
	InstanceId  uint32 `json:"instanceId,omitempty"`
	WearerId    uint32 `json:"wearerId,omitempty"`
	WearerIndex uint32 `json:"wearerIndex,omitempty"`
	Star        uint32 `json:"star,omitempty"`
}

func (i *ItemModel) GetItemPosterMap() map[uint32]*ItemPosterInfo {
	if i == nil {
		return nil
	}
	if i.ItemPosterMap == nil {
		i.ItemPosterMap = make(map[uint32]*ItemPosterInfo)
	}
	return i.ItemPosterMap
}

func (i *ItemModel) GetItemPosterInfo(instanceId uint32) *ItemPosterInfo {
	list := i.GetItemPosterMap()
	info, ok := list[instanceId]
	if !ok {
		return nil
	}
	return info
}

func (i *ItemModel) AddItemPoster(posterId uint32) *ItemPosterInfo {
	conf := gdconf.GetPosterAllInfo(posterId)
	list := i.GetItemPosterMap()
	if conf == nil || list == nil ||
		!conf.PosterIllustration.IsShow {
		log.Game.Warnf("添加Poster失败,数据异常或不存在PosterId:%v", posterId)
		return nil
	}
	instanceId := i.NextInstanceIndex()
	info := newItemPosterInfo(conf, instanceId)
	list[instanceId] = info

	return info
}

func newItemPosterInfo(conf *gdconf.PosterAllInfo, instanceId uint32) *ItemPosterInfo {
	return &ItemPosterInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemId:   uint32(conf.PosterInfo.GetItemID()),
			ItemType: proto.EBagItemTag_EBagItemTag_Poster,
			PackType: proto.PackType_PackType_Inventory,
		},
		PosterId:   conf.PosterId,
		InstanceId: instanceId,
		WearerId:   0,
		Star:       1,
	}
}

func (p *ItemPosterInfo) SetWearer(wearerId, wearerIndex uint32) {
	p.WearerId = wearerId
	p.WearerIndex = wearerIndex
}

func (p *ItemPosterInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  p.ItemId,
			ItemTag: p.ItemType,
			Item: &proto.ItemInfo_Poster{
				Poster: p.PosterInstance(),
			},
		},
		PackType: p.PackType,
	}
	return info
}

func (p *ItemPosterInfo) PosterInstance() *proto.PosterInstance {
	info := &proto.PosterInstance{
		PosterId:   p.PosterId,
		InstanceId: p.InstanceId,
		WearerId:   p.WearerId,
		Star:       p.Star,
	}
	return info
}

func (p *ItemPosterInfo) BasePoster() *proto.BasePoster {
	if p == nil {
		return nil
	}
	return &proto.BasePoster{
		PosterId:   p.PosterId,
		PosterStar: p.Star,
	}
}

type ItemInscriptionInfo struct {
	*ItemBaseInfo
	InscriptionId    uint32 `json:"inscriptionId,omitempty"`
	Level            uint32 `json:"level,omitempty"`
	WeaponInstanceId uint32 `json:"weaponInstanceId,omitempty"`
}

func (i *ItemModel) GetItemInscriptionMap() map[uint32]*ItemInscriptionInfo {
	if i == nil {
		return nil
	}
	if i.ItemInscriptionMap == nil {
		i.ItemInscriptionMap = make(map[uint32]*ItemInscriptionInfo)
	}
	return i.ItemInscriptionMap
}

func (i *ItemModel) AddItemInscription(inscriptionId uint32) *ItemInscriptionInfo {
	conf := gdconf.GetInscriptionAllInfo(inscriptionId)
	list := i.GetItemInscriptionMap()
	if conf == nil || conf.InscriptionInfo == nil || list == nil {
		log.Game.Warnf("添加Inscription失败,数据异常或不存在InscriptionId:%v", inscriptionId)
		return nil
	}
	if old := list[conf.InscriptionId]; old != nil {
		// Inscription ownership is unique. Reacquiring an unlock preserves its
		// existing level and equipped weapon; it never resets that progress.
		return old
	}
	info := &ItemInscriptionInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemId:   uint32(conf.InscriptionInfo.GetItemID()),
			ItemType: proto.EBagItemTag_EBagItemTag_Inscription,
			PackType: proto.PackType_PackType_Inventory,
		},
		InscriptionId:    conf.InscriptionId,
		Level:            1,
		WeaponInstanceId: 0,
	}
	list[conf.InscriptionId] = info

	return info
}

func (i *ItemInscriptionInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  i.ItemId,
			ItemTag: i.ItemType,
			Item: &proto.ItemInfo_Inscription{
				Inscription: i.GetPbInscription(),
			},
		},
		PackType: i.PackType,
	}
	return info
}

func (i *ItemInscriptionInfo) GetPbInscription() *proto.Inscription {
	info := &proto.Inscription{
		InscriptionId:    i.InscriptionId,
		Level:            i.Level,
		WeaponInstanceId: i.WeaponInstanceId,
	}
	return info
}

type ItemPetInfo struct {
	*ItemBaseInfo
	InstanceId   uint32              `json:"instanceId,omitempty"`     // 索引id
	Name         string              `json:"name,omitempty"`           // 宠物昵称
	Level        uint32              `json:"level,omitempty"`          // 等级
	NatureId     uint32              `json:"natureId,omitempty"`       // 习性id
	SpecialColor bool                `json:"special_color,omitempty"`  // 是否异色
	IntegrityId  uint32              `json:"integrityId,omitempty"`    // 完整度id // 完美无瑕 非常好 残缺
	Integrity    []*PetIntegrityData `json:"integrity,omitempty"`      // 宠物属性
	Star         uint32              `json:"star,omitempty"`           // 星级
	CatchSceneId uint32              `json:"catch_scene_id,omitempty"` // 捕捉的场景
	CatchAreaId  uint32              `json:"catch_area_id,omitempty"`  // 捕捉的区域
	CatchTime    int64               `json:"catch_time,omitempty"`     // 捕捉的时间
	Size         uint32              `json:"size,omitempty"`           // 大小
	Weight       uint32              `json:"weight,omitempty"`         // 重量
	BadgeId      uint32              `json:"badgeId,omitempty"`        // 佩戴徽章id
	BadgeIds     []uint32            `json:"badgeIds,omitempty"`       // 解锁的 徽章ids
}

type PetIntegrityData struct {
	Attr  proto.PetAttribute `json:"attr"`
	Value uint32             `json:"value"`
}

func (i *ItemModel) GetItemPetInfoMap() map[uint32]*ItemPetInfo {
	if i == nil {
		return nil
	}
	if i.ItemPetInfoMap == nil {
		i.ItemPetInfoMap = make(map[uint32]*ItemPetInfo)
	}
	return i.ItemPetInfoMap
}

func (i *ItemModel) AddItemPet(petId uint32) *ItemPetInfo {
	if i == nil {
		return nil
	}
	list := i.GetItemPetInfoMap()
	instanceId, ok := i.nextFreeGearIndex(i.InstanceIndex)
	if !ok {
		return nil
	}
	i.InstanceIndex = instanceId
	info := &ItemPetInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemId:   petId,
			ItemType: proto.EBagItemTag_EBagItemTag_Pet,
			PackType: proto.PackType_PackType_Inventory,
		},
		InstanceId:   instanceId,
		Name:         "",
		Level:        1,
		NatureId:     131,
		SpecialColor: true,
		IntegrityId:  100020,
		Integrity:    make([]*PetIntegrityData, 0),
		Star:         1,
		CatchSceneId: 1,
		CatchAreaId:  0,
		CatchTime:    time.Now().Unix(),
		Size:         500,
		Weight:       391869,
		BadgeId:      0,
		BadgeIds:     make([]uint32, 0),
	}
	list[instanceId] = info

	return info
}

func (i *ItemPetInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  i.ItemId,
			ItemTag: i.ItemType,
			Item: &proto.ItemInfo_Pet{
				Pet: i.GetPbPetInstance(),
			},
		},
		PackType: i.PackType,
	}
	return info
}

func (i *ItemPetInfo) GetPbPetInstance() *proto.PetInstance {
	attributes := make([]*proto.PetIntegrityData, 0, len(i.Integrity))
	for _, v := range i.Integrity {
		if v != nil {
			attributes = append(attributes, &proto.PetIntegrityData{Attr: v.Attr, Value: v.Value})
		}
	}
	return &proto.PetInstance{
		ItemId:       i.ItemId,
		InstanceId:   i.InstanceId,
		Name:         i.Name,
		Level:        i.Level,
		NatureId:     i.NatureId,
		SpecialColor: i.SpecialColor,
		IntegrityId:  i.IntegrityId,
		Integrity:    attributes,
		Star:         i.Star,
		CatchSceneId: i.CatchSceneId,
		CatchAreaId:  i.CatchAreaId,
		CatchTime:    i.CatchTime,
		Size:         i.Size,
		Weight:       i.Weight,
		BadgeId:      i.BadgeId,
		BadgeIds:     i.BadgeIds,
	}
}

type ItemHeadInfo struct {
	*ItemBaseInfo
	HeadId  uint32 `json:"headId,omitempty"`
	AddTime int64  `json:"addTime,omitempty"`
}

func (i *ItemModel) GetItemHeadMap() map[uint32]*ItemHeadInfo {
	if i.ItemHeadMap == nil {
		i.ItemHeadMap = map[uint32]*ItemHeadInfo{
			41101: {
				ItemBaseInfo: &ItemBaseInfo{
					ItemId:   41101,
					ItemType: proto.EBagItemTag_EBagItemTag_Head,
					PackType: proto.PackType_PackType_Inventory,
				},
				HeadId:  41101,
				AddTime: time.Now().Unix(),
			},
		}
	}
	return i.ItemHeadMap
}

func (i *ItemModel) GetHeads() []uint32 {
	list := make([]uint32, 0)
	for id, _ := range i.GetItemHeadMap() {
		list = append(list, id)
	}
	return list
}

func (i *ItemModel) AddHead(head uint32) *ItemHeadInfo {
	list := i.GetItemHeadMap()
	if info, ok := list[head]; ok {
		return info
	}
	info := &ItemHeadInfo{
		ItemBaseInfo: &ItemBaseInfo{
			ItemId:   head,
			ItemType: proto.EBagItemTag_EBagItemTag_Head,
			PackType: proto.PackType_PackType_Inventory,
		},
		HeadId:  head,
		AddTime: time.Now().Unix(),
	}
	list[head] = info
	return info
}

func (i *ItemHeadInfo) ItemDetail() *proto.ItemDetail {
	info := &proto.ItemDetail{
		MainItem: &proto.ItemInfo{
			ItemId:  i.ItemId,
			ItemTag: i.ItemType,
			Item: &proto.ItemInfo_BaseItem{
				BaseItem: &proto.BaseItem{
					ItemId: i.HeadId,
				},
			},
		},
		PackType: i.PackType,
	}
	return info
}

type FurnitureItemInfo struct {
	ItemId uint32 `json:"itemId,omitempty"`
	Num    int64  `json:"num,omitempty"`
}

func (i *ItemModel) GetFurnitureItemMap() map[uint32]*FurnitureItemInfo {
	if i.FurnitureItemMap == nil {
		i.FurnitureItemMap = make(map[uint32]*FurnitureItemInfo)
	}
	return i.FurnitureItemMap
}

func (i *ItemModel) GetFurnitureItemInfo(itemId uint32) *FurnitureItemInfo {
	furnitureMap := i.GetFurnitureItemMap()
	info, ok := furnitureMap[itemId]
	if !ok {
		info = &FurnitureItemInfo{
			ItemId: itemId,
			Num:    0,
		}
		furnitureMap[itemId] = info
	}
	return info
}

func (i *ItemModel) FurnitureItemInfo() []*proto.BaseItem {
	itemMap := i.GetFurnitureItemMap()
	list := make([]*proto.BaseItem, 0)
	for _, v := range itemMap {
		alg.AddList(&list, v.BaseItem())
	}
	return list
}

// 摆放家具
func (i *ItemModel) AddFurnitureItem(item uint32) {
	furnitureItem := i.GetFurnitureItemInfo(item)
	furnitureItem.Num++
}

// 验证家具数量
func (i *ItemModel) CheckFurnitureItem(item uint32) bool {
	furnitureItem := i.GetFurnitureItemInfo(item)
	itemInfo := i.GetItemBaseInfo(item)
	if itemInfo == nil || furnitureItem == nil {
		return false
	}
	if itemInfo.Num < furnitureItem.Num+1 {
		return false
	}
	return true
}

// 回收家具
func (i *ItemModel) DelFurnitureItem(item uint32) {
	furnitureItem := i.GetFurnitureItemInfo(item)
	if furnitureItem.Num >= 1 {
		furnitureItem.Num--
	}
}

func (f *FurnitureItemInfo) BaseItem() *proto.BaseItem {
	return &proto.BaseItem{
		ItemId: f.ItemId,
		Num:    f.Num,
	}
}

// 背包事务
type ItemTransaction struct {
	Error      error
	close      bool
	i          *ItemModel
	baseItem   map[uint32]int64
	PackNotice *proto.PackNotice
}

// 创建新的事务
func (i *ItemModel) Begin() (*ItemTransaction, error) {
	timer := time.NewTimer(time.Second * 1)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil, errors.New("事务锁获取超时")
	default:
		i.transactionLock.Lock()
		t := &ItemTransaction{
			i:        i,
			baseItem: make(map[uint32]int64),
		}
		return t, nil
	}
}

// 提交事务
func (t *ItemTransaction) Commit() (tx *ItemTransaction) {
	defer func() {
		if !t.close {
			t.close = true
			t.i.transactionLock.Unlock()
		}
	}()
	if t.Error != nil {
		return
	}
	t.PackNotice = &proto.PackNotice{
		Status: proto.StatusCode_StatusCode_Ok,
		Items:  make([]*proto.ItemDetail, 0),
	}
	for id, num := range t.baseItem {
		info := t.i.GetItemBaseInfo(id)
		if info == nil {
			continue
		}
		info.Num -= num
		alg.AddList(&t.PackNotice.Items, info.ItemDetail())
	}
	return t
}

// 撤销事务
func (t *ItemTransaction) Rollback() {
	defer func() {
		if !t.close {
			t.close = true
			t.i.transactionLock.Unlock()
		}
	}()
}

func (t *ItemTransaction) DelBaseItem(id uint32, num int64) (tx *ItemTransaction) {
	t.baseItem[id] += num
	info := t.i.GetItemBaseInfo(id)
	if info == nil || info.Num < t.baseItem[id] {
		t.Error = fmt.Errorf("扣除物品:%v数量:%v 失败,原因:物品数量不足", id, num)
		return t
	}
	return t
}
