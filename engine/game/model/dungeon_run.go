package model

import (
	"encoding/json"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"sort"
	"time"
)

// Resolve the client handbook category through the shipped flag relations.
func journeyDungeonManual(dungeon uint32) uint32 {
	for id, manual := range gdconf.GetManualConfigureMap() {
		if manual == nil {
			continue
		}
		for _, item := range manual.ManualItems {
			flag := gdconf.GetFlagConfigure(uint32(item.GetFlagID()))
			if flag == nil {
				continue
			}
			for _, part := range flag.FlagGroupInfo {
				if uint32(part.GetRelationID()) == dungeon {
					return id
				}
			}
		}
	}
	return 0
}

type DungeonDrop struct {
	SakuraActivity  uint32             `json:"sakuraActivity,omitempty"`
	ChestPreview    bool               `json:"chest_preview,omitempty"`
	LocalActivity   bool               `json:"localActivity,omitempty"`
	PersistentWorld bool               `json:"persistentWorld,omitempty"`
	Index           uint32             `json:"index"`
	Slots           []uint32           `json:"slots,omitempty"`
	Discarded       map[int]bool       `json:"discarded,omitempty"`
	Picked          bool               `json:"picked"`
	Selected        map[int]bool       `json:"selected,omitempty"`
	Granted         map[int]bool       `json:"granted,omitempty"`
	Stacks          []LifeBalance      `json:"stacks,omitempty"`
	Weapons         []*ItemWeaponInfo  `json:"weapons,omitempty"`
	Armors          []*ItemArmorInfo   `json:"armors,omitempty"`
	Posters         []*ItemPosterInfo  `json:"posters,omitempty"`
	Fashions        []*ItemFashionInfo `json:"fashions,omitempty"`
}

func NewDungeonDrop(index uint32, stacks []LifeBalance, gear []EBagItemTag) *DungeonDrop {
	d := &DungeonDrop{Index: index, Stacks: stacks}
	for _, value := range gear {
		switch v := value.(type) {
		case *ItemWeaponInfo:
			d.Weapons = append(d.Weapons, v)
		case *ItemArmorInfo:
			d.Armors = append(d.Armors, v)
		case *ItemPosterInfo:
			d.Posters = append(d.Posters, v)
		case *ItemFashionInfo:
			d.Fashions = append(d.Fashions, v)
		}
	}
	return d
}
func (d *DungeonDrop) Gear() []EBagItemTag {
	out := []EBagItemTag{}
	for _, v := range d.Weapons {
		out = append(out, v)
	}
	for _, v := range d.Armors {
		out = append(out, v)
	}
	for _, v := range d.Posters {
		out = append(out, v)
	}
	for _, v := range d.Fashions {
		out = append(out, v)
	}
	return out
}
func (d *DungeonDrop) Items(pack proto.PackType) []*proto.ItemDetail {
	out := []*proto.ItemDetail{}
	for _, v := range d.Stacks {
		out = append(out, (&ItemBaseInfo{ItemId: v.ID, Num: v.Count, ItemType: v.Tag, PackType: pack}).ItemDetail())
	}
	for _, value := range d.Gear() {
		item := value.ItemDetail()
		item.PackType = pack
		out = append(out, item)
	}
	for i, item := range out {
		if i < len(d.Slots) && item.MainItem != nil && pack != proto.PackType_PackType_Inventory {
			item.MainItem.TempPackIndex = d.Slots[i]
		}
	}
	return out
}

type DungeonKill struct {
	Monster uint32 `json:"monster"`
	Tag     int32  `json:"tag"`
	Drop    uint32 `json:"drop"`
}
type DungeonRun struct {
	ActivityChestClaims map[uint32]bool         `json:"activityChestClaims,omitempty"`
	AbyssBonus          proto.AbyssRankType     `json:"abyssBonus,omitempty"`
	ZeroKills           map[string]*DungeonKill `json:"zero_index_kills,omitempty"`
	ZeroMonsterSession  string                  `json:"-"`
	ZeroMonsterEpoch    uint32                  `json:"zero_monster_epoch,omitempty"`
	ZeroMonsterNonce    uint32                  `json:"zero_monster_nonce,omitempty"`
	FeePaid             bool                    `json:"fee_paid,omitempty"`
	NextTemp            uint32                  `json:"next_temp"`
	NextSlot            uint32                  `json:"next_slot"`
	ID                  uint32                  `json:"id"`
	Parent              uint32                  `json:"parent"`
	Entered             int64                   `json:"entered"`
	Started             int64                   `json:"started"`
	Ended               int64                   `json:"ended"`
	Won                 bool                    `json:"won"`
	Failed              bool                    `json:"failed"`
	Abandoned           bool                    `json:"abandoned"`
	Exited              bool                    `json:"exited"`
	Star                uint32                  `json:"star"`
	Kills               map[uint32]*DungeonKill `json:"kills,omitempty"`
	Boxes               map[uint32]bool         `json:"boxes,omitempty"`
	Coins               map[uint32]bool         `json:"coins,omitempty"`
	Drops               map[uint32]*DungeonDrop `json:"drops,omitempty"`
	Plan                *DungeonDrop            `json:"plan,omitempty"`
	Receipt             []byte                  `json:"receipt,omitempty"`
}

func (r *DungeonRun) AllKills() []*DungeonKill {
	if r == nil {
		return nil
	}
	out := make([]*DungeonKill, 0, len(r.Kills)+len(r.ZeroKills))
	for _, k := range r.Kills {
		out = append(out, k)
	}
	for _, k := range r.ZeroKills {
		out = append(out, k)
	}
	return out
}

func (s *Player) EnterDungeonRun(id, parent uint32, now time.Time) {
	s.DungeonRun = &DungeonRun{AbyssBonus: s.GameplayState().AbyssBonus, ID: id, Parent: parent, Entered: now.UnixMilli(), Kills: map[uint32]*DungeonKill{}, Boxes: map[uint32]bool{}, Coins: map[uint32]bool{}, Drops: map[uint32]*DungeonDrop{}}
}
func (m *DungeonModel) EnsureDungeonInScene(scene, id uint32) *DungeonInfo {
	if m.SceneDungeons == nil {
		m.SceneDungeons = map[uint32]map[uint32]*DungeonInfo{}
	}
	if m.SceneDungeons[scene] == nil {
		m.SceneDungeons[scene] = map[uint32]*DungeonInfo{}
	}
	if current := m.SceneDungeons[scene][id]; current != nil {
		return current
	}
	value := &DungeonInfo{DungeonID: id}
	observedElsewhere := false
	for other, records := range m.SceneDungeons {
		if other != scene && records[id] != nil {
			observedElsewhere = true
		}
	}
	if original := m.GetDungeonMap()[id]; original != nil && !observedElsewhere {
		raw, _ := json.Marshal(original)
		json.Unmarshal(raw, value)
	}
	m.SceneDungeons[scene][id] = value
	m.GetDungeonMap()[id] = value
	return value
}
func (s *Player) StartDungeon(now time.Time, info *DungeonInfo) proto.StatusCode {
	run := s.DungeonRun
	if run == nil || run.Abandoned || run.Receipt != nil || run.Ended > 0 {
		return proto.StatusCode_StatusCode_PlayerNotInDungeon
	}
	if run.Started > 0 {
		return 1
	}
	if info.EnterTimes == math.MaxUint32 {
		return proto.StatusCode_StatusCode_SysErr
	}
	run.Started = now.UnixMilli()
	info.EnterTimes++
	info.LastEnterTime = now.Unix()
	info.RunStartedAt = now.Unix()
	info.RunEnded = false
	return 1
}
func (s *Player) CompleteDungeon(now time.Time, info *DungeonInfo, costs map[uint32]int64, plan *DungeonDrop, allTasks, questReward bool) (*proto.DungeonFinishRsp, []*proto.ItemDetail) {
	rsp := &proto.DungeonFinishRsp{Status: proto.StatusCode_StatusCode_DungeonCantReward}
	run := s.DungeonRun
	if run == nil || run.ID != info.DungeonID || run.Abandoned {
		return rsp, nil
	}
	if run.Receipt != nil {
		return run.FinishResponse(), nil
	}
	if run.Started <= 0 || run.Ended < run.Started || !run.Won || run.Failed {
		return rsp, nil
	}
	if info.FinishTimes == math.MaxUint32 || plan == nil {
		rsp.Status = proto.StatusCode_StatusCode_SysErr
		return rsp, nil
	}
	granted, changed, status := s.GameplayTransaction(costs, plan.Stacks, plan.Gear(), func() {
		if len(costs) > 0 {
			run.FeePaid = true
		}
		// The dungeon party can differ from the open-world party.
		s.recordTeamVictory(&info.TeamInfo)
		info.FinishTimes++
		info.LastFinishTime = now.Unix()
		info.LastRunDurationSeconds = (run.Ended - run.Started) / 1000
		info.AllTaskFinished = info.AllTaskFinished || allTasks
		if questReward {
			info.TaskFinishReward = proto.RewardStatus_RewardStatus_Reward
		}
		for _, drop := range run.Drops {
			if drop.Granted == nil {
				drop.Granted = map[int]bool{}
			}
			for i := range drop.Items(proto.PackType_PackType_TempPack) {
				if (drop.Picked || drop.Selected[i]) && !drop.Discarded[i] {
					drop.Granted[i] = true
				}
			}
		}
		for index := range run.Coins {
			found := false
			for _, old := range info.Coins {
				if old == index {
					found = true
				}
			}
			if !found {
				info.Coins = append(info.Coins, index)
			}
		}
		for _, kill := range run.AllKills() {
			found := false
			for _, old := range info.Monsters {
				if old == kill.Monster {
					found = true
				}
			}
			if !found {
				info.Monsters = append(info.Monsters, kill.Monster)
			}
		}
	})
	rsp.Status = status
	if status != 1 {
		return rsp, nil
	}
	rsp.SceneId = run.Parent
	s.RecordAbyssCompletion(run.ID, (&info.TeamInfo).Team(), abyssDurationMS(run.Started, run.Ended), now, run.AbyssBonus)
	s.RecordActivityEvent(116, run.ID, 1)
	if gdconf.GetActivityCatalog() != nil {
		if cfg := gdconf.GetDungeonConfigure(run.ID); cfg != nil && cfg.NewMissionType == 7 {
			s.RecordActivityEvent(117, run.ID, 1)
			if manual := journeyDungeonManual(run.ID); manual != 0 {
				s.RecordActivityEvent(166, manual, 1)
			}
		}
	}
	s.RecordActivityEvent(6, run.ID, 1)
	s.RecordActivityEvent(105, run.Parent, 1)
	rsp.DungeonData = info.DungeonData()
	rsp.Rewards = granted
	rsp.UpdateItems = changed
	run.Receipt, _ = pb.Marshal(rsp)
	s.SetActiveTime()
	return rsp, changed
}

func (d *DungeonDrop) Pick(index int32) []*proto.ItemDetail {
	items := d.Items(proto.PackType_PackType_TempPack)
	out := []*proto.ItemDetail{}
	if d.Selected == nil {
		d.Selected = map[int]bool{}
	}
	for i, item := range items {
		if (index == -1 || int(index) == i) && !d.Picked && !d.Selected[i] && !d.Discarded[i] {
			d.Selected[i] = true
			out = append(out, item)
		}
	}
	return out
}
func (d *DungeonDrop) PickedRewards() ([]LifeBalance, []EBagItemTag) {
	stacks := []LifeBalance{}
	gear := []EBagItemTag{}
	i := 0
	for _, value := range d.Stacks {
		if (d.Picked || d.Selected[i]) && !d.Discarded[i] && !d.Granted[i] {
			stacks = append(stacks, value)
		}
		i++
	}
	for _, value := range d.Gear() {
		if (d.Picked || d.Selected[i]) && !d.Discarded[i] && !d.Granted[i] {
			gear = append(gear, value)
		}
		i++
	}
	return stacks, gear
}

// The receipt seals the main reward, not the remaining on-ground drops.
func (s *Player) GrantDungeonDrop(d *DungeonDrop, pick int32) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.GrantDungeonDropWithCosts(d, pick, nil, nil)
}

func (s *Player) GrantDungeonDropWithCosts(d *DungeonDrop, pick int32, costs map[uint32]int64, commit func()) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	stacks, gear, slots := []LifeBalance{}, []EBagItemTag{}, []int{}
	allGear := d.Gear()
	for i := 0; i < len(d.Stacks)+len(allGear); i++ {
		if (pick == -1 || int(pick) == i) && !d.Granted[i] && !d.Discarded[i] {
			// Old saved receipts predate the Granted ledger: their selected
			// slots were included in the original transaction already.
			if d.Granted == nil && (d.Picked || d.Selected[i]) {
				continue
			}
			slots = append(slots, i)
			if i < len(d.Stacks) {
				stacks = append(stacks, d.Stacks[i])
			} else {
				gear = append(gear, allGear[i-len(d.Stacks)])
			}
		}
	}
	if len(slots) == 0 {
		return nil, nil, 1
	}
	return s.GameplayTransaction(costs, stacks, gear, func() {
		if d.Granted == nil {
			d.Granted = map[int]bool{}
			for i := range d.Items(proto.PackType_PackType_TempPack) {
				if d.Picked || d.Selected[i] {
					d.Granted[i] = true
				}
			}
		}
		if d.Selected == nil {
			d.Selected = map[int]bool{}
		}
		for _, i := range slots {
			d.Granted[i], d.Selected[i] = true, true
		}
		if commit != nil {
			commit()
		}
	})
}

func (s *Player) AddDungeonDrop(drop *DungeonDrop) bool {
	run := s.DungeonRun
	if run == nil || drop == nil || len(drop.Gear()) > 1000 || run.NextTemp > 1000000-uint32(len(drop.Gear())) {
		return false
	}
	count := len(drop.Stacks) + len(drop.Gear())
	if count > 1000 || run.NextSlot > math.MaxUint32-uint32(count) {
		return false
	}
	drop.Slots = make([]uint32, count)
	for i := range drop.Slots {
		run.NextSlot++
		drop.Slots[i] = run.NextSlot
	}
	for _, value := range drop.Gear() {
		run.NextTemp++
		id := uint32(0x80000000) + run.NextTemp
		switch v := value.(type) {
		case *ItemWeaponInfo:
			v.InstanceId = id
		case *ItemArmorInfo:
			v.InstanceId = id
		case *ItemPosterInfo:
			v.InstanceId = id
		}
	}
	if run.Drops == nil {
		run.Drops = map[uint32]*DungeonDrop{}
	}
	run.Drops[drop.Index] = drop
	return true
}

// Indices remain stable across sorting, discarding and saved-game reloads.
func (r *DungeonRun) TempPack() *proto.TempPack {
	pack := &proto.TempPack{MaxSize: 30}
	if r == nil || r.Receipt != nil || r.Abandoned || r.Exited {
		return pack
	}
	for _, drop := range r.Drops {
		for i, item := range drop.Items(proto.PackType_PackType_TempPack) {
			if (drop.Picked || drop.Selected[i]) && !drop.Discarded[i] && !drop.Granted[i] {
				pack.ItemInfos = append(pack.ItemInfos, item.MainItem)
			}
		}
	}
	sort.Slice(pack.ItemInfos, func(i, j int) bool { return pack.ItemInfos[i].TempPackIndex < pack.ItemInfos[j].TempPackIndex })
	return pack
}

func (r *DungeonRun) DiscardTempItem(index uint32) bool {
	if r == nil || r.Receipt != nil || r.Abandoned || r.Exited || index == 0 {
		return false
	}
	for _, drop := range r.Drops {
		for i, slot := range drop.Slots {
			if slot == index && (drop.Picked || drop.Selected[i]) && !drop.Granted[i] {
				if drop.Discarded == nil {
					drop.Discarded = map[int]bool{}
				}
				drop.Discarded[i] = true
				return true
			}
		}
	}
	return false
}

func (r *DungeonRun) FinishResponse() *proto.DungeonFinishRsp {
	rsp := &proto.DungeonFinishRsp{Status: proto.StatusCode_StatusCode_SysErr}
	if r == nil || len(r.Receipt) == 0 || pb.Unmarshal(r.Receipt, rsp) != nil {
		return &proto.DungeonFinishRsp{Status: proto.StatusCode_StatusCode_SysErr}
	}
	return rsp
}
