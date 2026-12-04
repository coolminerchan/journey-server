package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/alg"
	"gucooing/lolo/protocol/proto"
	"math/rand/v2"
	"sync/atomic"
	"time"
)

type TreasureBox struct {
	FeePaid      bool  `json:"fee_paid,omitempty"`
	PreviewSlots []int `json:"preview_slots,omitempty"`
	// RPC receipts belong to the current preview session. Besides stale packet
	// IDs, their generated protobuf oneofs cannot be restored by encoding/json.
	// Persist Selected/LootClaimed as the durable ledger; ignore old v2 caches.
	PickupReceipts  map[uint32]*TreasurePickupReceipt `json:"-"`
	PreviewSession  string                            `json:"-"`
	PreviewReady    bool                              `json:"-"`
	Index           uint32                            `json:"index,omitempty"`           // 序号
	BoxId           uint32                            `json:"boxId,omitempty"`           // id
	Type            proto.ETreasureBoxType            `json:"type,omitempty"`            // 类型
	State           proto.TreasureBoxState            `json:"state,omitempty"`           // 状态
	NextRefreshTime int64                             `json:"nextRefreshTime,omitempty"` // legacy Unix seconds or captured Unix milliseconds
	Loot            *DungeonDrop                      `json:"loot,omitempty"`
	LocalOpened     bool                              `json:"localOpened,omitempty"`
	LootClaimed     bool                              `json:"lootClaimed,omitempty"`
}

type TreasurePickupReceipt struct {
	Pick  int32               `json:"pick"`
	Items []*proto.ItemDetail `json:"items"`
}

// Captured protocol timestamps are milliseconds; older local engines persisted
// seconds. Contemporary seconds and milliseconds have disjoint magnitudes.
// Convert at comparison/wire boundaries, leaving the stored evidence intact.
func (t *TreasureBox) RefreshMillis() int64 {
	value := t.NextRefreshTime
	if value > 0 && value < 100_000_000_000 {
		return value * 1000
	}
	return value
}

func (t *TreasureBox) RefreshExpired(now time.Time) bool {
	return t.NextRefreshTime > 0 && t.RefreshMillis() <= now.UnixMilli()
}

func (t *TreasureBox) TreasureBoxData() *proto.TreasureBoxData {
	info := &proto.TreasureBoxData{
		Index:           t.Index,
		BoxId:           t.BoxId,
		Type:            t.Type,
		State:           t.State,
		NextRefreshTime: t.RefreshMillis(),
		Rewards:         make([]*proto.ItemDetail, 0),
	}
	// A locally staged static box is still available after a reconnect until
	// Pickup commits its claim. Imported Open snapshots have LocalOpened=false
	// and retain their original claimed state.
	if t.Index < 0x60000000 && t.LocalOpened && t.Loot != nil && !t.LootClaimed {
		info.State = proto.TreasureBoxState_TreasureBoxState_Close
	}

	return info
}

// 当前场景的临时背包
type SceneTempPack struct {
	MonsterZeroDrops   map[string]uint32
	MonsterZeroIDs     map[string]uint32
	ZeroMonsterSession string
	ZeroMonsterEpoch   uint32
	ZeroMonsterNonce   uint32
	index              atomic.Uint32
	TempPack           []EBagItemTag        // 玩家临时背包-临时快照
	TempAreaPack       map[uint32]*DropItem // 掉落物
	WorldDrops         map[uint32]*DungeonDrop
	MonsterDrops       map[uint32]uint32
	MonsterIDs         map[uint32]uint32
}

func (d *SceneTempPack) StageWorldDrop(stacks []LifeBalance, gear []EBagItemTag) *DungeonDrop {
	if d.WorldDrops == nil {
		d.WorldDrops = map[uint32]*DungeonDrop{}
		d.MonsterDrops = map[uint32]uint32{}
		d.MonsterIDs = map[uint32]uint32{}
	}
	if len(d.WorldDrops) >= 10000 {
		return nil
	}
	index := d.index.Add(1)
	drop := NewDungeonDrop(index, stacks, gear)
	drop.Slots = make([]uint32, len(stacks)+len(gear))
	for i := range drop.Slots {
		drop.Slots[i] = index*1024 + uint32(i) + 1
	}
	for i, value := range drop.Gear() {
		id := uint32(0x40000000) + index*1024 + uint32(i)
		switch v := value.(type) {
		case *ItemWeaponInfo:
			v.InstanceId = id
		case *ItemArmorInfo:
			v.InstanceId = id
		case *ItemPosterInfo:
			v.InstanceId = id
		}
	}
	d.WorldDrops[index] = drop
	return drop
}

type DropItem struct {
	Index uint32
	Items []EBagItemTag
}

func (d *DropItem) PbDropItem() *proto.DropItem {
	if d == nil {
		return nil
	}
	info := &proto.DropItem{
		Index: d.Index,
		Items: make([]*proto.ItemDetail, len(d.Items)),
	}
	for i, item := range d.Items {
		info.Items[i] = item.ItemDetail()
	}
	return info
}

func newSceneTempPack() *SceneTempPack {
	return &SceneTempPack{
		TempPack:     make([]EBagItemTag, 0),
		TempAreaPack: make(map[uint32]*DropItem),
	}
}

// GenMonsterDead 生成怪物掉落物
// tag 怪物类型
// cold 是否必出
func (d *SceneTempPack) GenMonsterDead(s *Player, tag proto.EMonsterTag, cold bool) *DropItem {
	if tag == proto.EMonsterTag_EMonsterTag_Normal && !cold {
		return nil
	}
	index := d.index.Add(1)

	info := &DropItem{
		Index: index,
		Items: make([]EBagItemTag, 0),
	}

	//switch tag {
	//case proto.EMonsterTag_EMonsterTag_Normal: // 普通怪
	//// 数量1 品质低
	//case proto.EMonsterTag_EMonsterTag_Elite: // 精英怪
	//// 数量2 品质中低
	//case proto.EMonsterTag_EMonsterTag_Boss: // boss怪
	//// 数量3 品质中高
	//case proto.EMonsterTag_EMonsterTag_Special: // 特殊怪
	//}
	// TODO 直接纯随机
	if item := RandItemDetail(s.GetSceneModel().GetWorldLevel(), proto.EBagItemTag_EBagItemTag_Material); item != nil {
		info.Items = append(info.Items, item)
	}
	if item := RandItemDetail(s.GetSceneModel().GetWorldLevel(), proto.EBagItemTag_EBagItemTag_Weapon); item != nil {
		info.Items = append(info.Items, item)
	}
	if item := RandItemDetail(s.GetSceneModel().GetWorldLevel(), proto.EBagItemTag_EBagItemTag_Armor); item != nil {
		info.Items = append(info.Items, item)
	}

	d.TempAreaPack[index] = info
	return info
}

func (d *SceneTempPack) GetTempAreaPack(index uint32) *DropItem {
	return d.TempAreaPack[index]
}

func RandItemDetail(worldLevel uint32, tag proto.EBagItemTag) EBagItemTag {
	conf := gdconf.RandItemByNewBagItemTag(tag)
	switch tag {
	case proto.EBagItemTag_EBagItemTag_Material: // 材料
		return &ItemBaseInfo{
			ItemId:   uint32(conf.ID),
			Num:      rand.Int64N(2*(int64(worldLevel)+1)) + 1,
			ItemType: proto.EBagItemTag(conf.NewBagItemTag),
			PackType: proto.PackType_PackType_TempStorageArea,
		}
	case proto.EBagItemTag_EBagItemTag_Weapon: // 武器
		info := GenItemWeaponInfo(uint32(conf.ID), alg.MinSlice(10, (worldLevel/5)+1))
		if info == nil {
			return nil
		}
		info.PackType = proto.PackType_PackType_TempStorageArea

		return info
	case proto.EBagItemTag_EBagItemTag_Armor: // 装备
	}

	return nil
}

func (d *SceneTempPack) Pickup(dropIndex uint32, pickIndex int32) []*proto.ItemDetail {
	temp, ok := d.TempAreaPack[dropIndex]
	if !ok {
		return nil
	}
	list := make([]*proto.ItemDetail, 0, len(temp.Items))
	for _, i := range temp.Items {
		i.SetPackType(proto.PackType_PackType_TempPack)
		alg.AddLists(&list, i.ItemDetail())
	}
	return list
}
