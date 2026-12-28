package model

import (
	"crypto/sha256"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"math"
	"sort"
	"time"
)

type LifeStudy struct {
	SkillID uint32 `json:"skillId"`
	From    uint32 `json:"from"`
	To      uint32 `json:"to"`
	Started int64  `json:"started"`
	Ends    int64  `json:"ends"`
}
type LifeActionReceipt struct {
	Signature [32]byte
	Response  pb.Message
}
type LifeActionSession struct {
	Login    string
	Receipts map[uint32]LifeActionReceipt
	Order    []uint32
	Floor    uint32
}

// Cache only successful mutations. Retries can re-read their original reply,
// while reusing the same packet for another mutation is rejected.
func (s *Player) LifeActionReplay(packet uint32, request pb.Message) (pb.Message, bool) {
	if s.LifeActions == nil || s.LifeActions.Login != s.LoginUUID {
		s.LifeActions = &LifeActionSession{Login: s.LoginUUID, Receipts: map[uint32]LifeActionReceipt{}}
	}
	if packet == 0 || packet <= s.LifeActions.Floor {
		return nil, true
	}
	raw, _ := pb.MarshalOptions{Deterministic: true}.Marshal(request)
	signature := sha256.Sum256(append([]byte(request.ProtoReflect().Descriptor().FullName()), raw...))
	if previous, ok := s.LifeActions.Receipts[packet]; ok {
		if previous.Signature != signature {
			return nil, true
		}
		return pb.Clone(previous.Response), true
	}
	return nil, false
}
func (s *Player) RememberLifeAction(packet uint32, request, response pb.Message) {
	raw, _ := pb.MarshalOptions{Deterministic: true}.Marshal(request)
	signature := sha256.Sum256(append([]byte(request.ProtoReflect().Descriptor().FullName()), raw...))
	session := s.LifeActions
	session.Receipts[packet] = LifeActionReceipt{signature, pb.Clone(response)}
	session.Order = append(session.Order, packet)
	if len(session.Order) > 64 {
		old := session.Order[0]
		session.Order = session.Order[1:]
		delete(session.Receipts, old)
		session.Floor = max(session.Floor, old)
	}
}

type LifeBalance struct {
	ID     uint32
	Count  int64
	Tag    proto.EBagItemTag
	Unique bool
}

// All costs, rewards and the life-state commit are one game-loop operation.
// No balance is published until every final value has been checked.
func (s *Player) LifeTransaction(costs map[uint32]int64, rewards []LifeBalance, commit func()) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	return s.GameplayTransaction(costs, rewards, nil, commit)
}
func (s *Player) GameplayTransaction(costs map[uint32]int64, rewards []LifeBalance, gear []EBagItemTag, commit func()) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	item := s.GetItemModel()
	item.transactionLock.Lock()
	defer item.transactionLock.Unlock()
	nextLevel, acceptedExp, validLevel := s.levelAfterRewards(rewards)
	if !validLevel {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	preparedGear, nextIndex, err := item.stageGameplayGear(gear)
	if err != nil {
		return nil, nil, proto.StatusCode_StatusCode_SysErr
	}
	balances := item.GetItemBaseMap()
	deltas := map[uint32]int64{}
	tags := map[uint32]proto.EBagItemTag{}
	for id, n := range costs {
		if id == 0 || n <= 0 || balances[id] == nil || balances[id].Num < n {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		deltas[id] = -n
	}
	grants := []*proto.ItemDetail{}
	uniqueGranted := map[uint32]bool{}
	for _, reward := range rewards {
		if reward.ID == 0 || reward.Count <= 0 || reward.Count > math.MaxInt32 {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		old := balances[reward.ID]
		if old != nil && (old.Num < 0 || old.ItemType != reward.Tag) {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		n := reward.Count
		if reward.Tag == 27 {
			n = int64(min(uint64(n), acceptedExp))
			acceptedExp -= uint64(n)
			if n == 0 {
				continue
			}
		}
		if reward.Unique {
			if old != nil && old.Num > 0 || uniqueGranted[reward.ID] {
				continue
			}
			n = 1
			uniqueGranted[reward.ID] = true
		}
		if deltas[reward.ID] > math.MaxInt64-n {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		deltas[reward.ID] += n
		tags[reward.ID] = reward.Tag
		grants = append(grants, (&ItemBaseInfo{ItemId: reward.ID, ItemType: reward.Tag, Num: n, PackType: proto.PackType_PackType_Inventory}).ItemDetail())
	}
	ids := []uint32{}
	for id, delta := range deltas {
		old := int64(0)
		if balances[id] != nil {
			old = balances[id].Num
		}
		if old < 0 || delta > 0 && old > math.MaxInt64-delta || delta < 0 && old < -delta {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool { return ids[a] < ids[b] })
	changed := []*proto.ItemDetail{}
	for _, id := range ids {
		if balances[id] == nil {
			balances[id] = &ItemBaseInfo{ItemId: id, ItemType: tags[id], PackType: proto.PackType_PackType_Inventory}
		}
		s.RecordExhibit(id)
		balances[id].Num += deltas[id]
		changed = append(changed, balances[id].ItemDetail())
	}
	newGear := item.commitGameplayGear(preparedGear, nextIndex)
	for _, gear := range preparedGear {
		if poster, ok := gear.(*ItemPosterInfo); ok {
			s.RecordPosterUnlock(poster.PosterId)
		}
	}
	grants = append(grants, newGear...)
	changed = append(changed, newGear...)
	if nextLevel != nil {
		s.GameplayLevel = nextLevel
		if gdconf.GetGameplayPlayerLevel(nextLevel.Level+1) == nil {
			for _, value := range balances {
				if value.ItemType == 27 && value.Num != 0 {
					value.Num = 0
					changed = append(changed, value.ItemDetail())
				}
			}
		}
	}
	if commit != nil {
		commit()
	}
	s.RecordActivityCosts(costs)
	for _, reward := range rewards {
		s.RecordActivityEvent(2, reward.ID, uint64(reward.Count))
	}
	return grants, changed, proto.StatusCode_StatusCode_Ok
}

func (s *Player) FinishLifeStudies(now time.Time) []*proto.LifeSkill {
	changed := []*proto.LifeSkill{}
	for kind, pending := range s.LifeStudies {
		if pending == nil || now.UnixMilli() < pending.Ends {
			continue
		}
		life := s.GetLifeInfo(proto.LifeType(kind))
		skill := findLifeSkill(life, pending.SkillID)
		// An imported/replaced skill must not be overwritten by an old local timer.
		if skill != nil && skill.Lv == pending.From && skill.StartStudyTime == pending.Started {
			skill.Lv = pending.To
			skill.StartStudyTime = -1
			s.SaveLifeInfo(life)
			changed = append(changed, life.LifeSkill)
			s.RecordSkillProgress(proto.LifeType(kind))
			s.RecordActivityEvent(159, uint32(kind), 1)
		}
		s.SetActiveTime()
		delete(s.LifeStudies, kind)
	}
	return changed
}
func findLifeSkill(life *proto.GetLifeInfoRsp, id uint32) *proto.SingleLifeSkillInfo {
	for _, skill := range life.GetLifeSkill().GetLifeSkillInfo() {
		if skill.SkillId == id {
			return skill
		}
	}
	return nil
}
func (s *Player) BeginLifeStudy(kind proto.LifeType, id uint32, level *gdconf.LifeSkillLevel, now time.Time, costs map[uint32]int64) (*proto.LifeSkill, []*proto.ItemDetail, proto.StatusCode) {
	life := s.GetLifeInfo(kind)
	if s.LifeStudies[uint32(kind)] != nil {
		return nil, nil, proto.StatusCode_StatusCode_CantLearningTwoSkill
	}
	for _, skill := range life.GetLifeSkill().GetLifeSkillInfo() {
		if skill.StartStudyTime > 0 {
			return nil, nil, proto.StatusCode_StatusCode_CantLearningTwoSkill
		}
	}
	if life.GetLifeBaseInfo().GetLevel() < level.RequiredLevel() {
		return nil, nil, proto.StatusCode_StatusCode_LifeLvNotEnough
	}
	if level.NeedTime < 0 || level.NeedTime > 31*86400 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if life.LifeSkill == nil {
		life.LifeSkill = &proto.LifeSkill{LifeType: kind}
	}
	skill := findLifeSkill(life, id)
	if skill == nil {
		skill = &proto.SingleLifeSkillInfo{SkillId: id, StartStudyTime: -1}
		life.LifeSkill.LifeSkillInfo = append(life.LifeSkill.LifeSkillInfo, skill)
	}
	if skill.Lv+1 != level.Level {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	_, items, status := s.LifeTransaction(costs, nil, func() {
		if s.LifeStudies == nil {
			s.LifeStudies = map[uint32]*LifeStudy{}
		}
		if level.NeedTime == 0 {
			skill.Lv = level.Level
			skill.StartStudyTime = -1
		} else {
			skill.StartStudyTime = now.UnixMilli()
			s.LifeStudies[uint32(kind)] = &LifeStudy{SkillID: id, From: skill.Lv, To: level.Level, Started: skill.StartStudyTime, Ends: now.Add(time.Duration(level.NeedTime) * time.Second).UnixMilli()}
		}
		s.SaveLifeInfo(life)
	})
	if status != 1 {
		return nil, nil, status
	}
	if level.NeedTime == 0 {
		s.RecordSkillProgress(kind)
		s.RecordActivityEvent(159, uint32(kind), 1)
	}
	return life.LifeSkill, items, status
}

func (s *Player) UpgradeLife(kind proto.LifeType, cfg *gdconf.LifeConfig) (*proto.LifeBaseInfo, []*proto.ItemDetail, proto.StatusCode) {
	life := s.GetLifeInfo(kind)
	base := life.LifeBaseInfo
	if base == nil {
		return nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	current := cfg.Levels[base.Level]
	if current == nil {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	if cfg.Levels[base.Level+1] == nil {
		return nil, nil, proto.StatusCode_StatusCode_LifeMaxLv
	}
	if current.UpgradeLevelByProficiency == 0 || base.ProficiencyValue < current.UpgradeLevelByProficiency {
		return nil, nil, proto.StatusCode_StatusCode_ProficiencyNotEnough
	}
	id, count := current.NeedItemID, current.NeedItemCount
	if kind == 2 {
		id, count = current.UpLevelNeedItemID, current.UpLevelNeedItemCount
	}
	if id == 0 || count < 0 {
		return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	costs := map[uint32]int64{}
	if count > 0 {
		costs[id] = count
	}
	_, items, status := s.LifeTransaction(costs, nil, func() { base.Level++; base.ProficiencyValue -= current.UpgradeLevelByProficiency; s.SaveLifeInfo(life) })
	return base, items, status
}

func (s *Player) ClaimLifeReward(kind proto.LifeType, id uint32, threshold uint64, rewards []LifeBalance) (*proto.LifeAchieve, []*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	life := s.GetLifeInfo(kind)
	ach := life.LifeAchieve
	if ach == nil || threshold == 0 {
		return nil, nil, nil, proto.StatusCode_StatusCode_BadReq
	}
	for _, claimed := range ach.RewardedLifeAchieveIdLst {
		if claimed == id {
			return ach, nil, nil, proto.StatusCode_StatusCode_BadReq
		}
	}
	var count uint64
	for _, record := range ach.LifeAchieve_ {
		if record.AchieveId == id {
			count = record.Count
			break
		}
	}
	if count < threshold {
		return ach, nil, nil, proto.StatusCode_StatusCode_ProficiencyNotEnough
	}
	granted, items, status := s.LifeTransaction(nil, rewards, func() { ach.RewardedLifeAchieveIdLst = append(ach.RewardedLifeAchieveIdLst, id); s.SaveLifeInfo(life) })
	return ach, granted, items, status
}
