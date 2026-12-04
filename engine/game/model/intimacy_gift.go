package model

import (
	"gucooing/lolo/db"
	"gucooing/lolo/protocol/proto"
	"time"
)

type FriendGiftCounter struct {
	Day  string `json:"day"`
	Used uint32 `json:"used"`
}

func (s *Player) IntimacyGiftsToday(now time.Time) uint32 {
	if c := s.FriendGifts; c != nil && c.Day == now.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02") {
		return c.Used
	}
	return 0
}
func (s *Player) GiveIntimacyItem(other, item, previous, points uint32, archived [2]*db.OFFriend, now time.Time) ([]*proto.ItemDetail, proto.StatusCode) {
	stored, e := db.ReadAtomicPlayerSnapshots(s.UserId)
	if e != nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	_, changed, status := s.rewardSnapshotWithCommit(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		used := p.IntimacyGiftsToday(now)
		if used >= GiftGlobalLimit("IntimacyGiftMaxUseNumber", 0) {
			return nil, nil, proto.StatusCode_StatusCode_FriendIntimacyDayGiftLimit
		}
		stock := p.GetItemModel().GetItemBaseMap()[item]
		if stock == nil || stock.ItemType != proto.EBagItemTag_EBagItemTag_IntimacyGift || stock.Num < 1 {
			return nil, nil, proto.StatusCode_StatusCode_ItemNotEnough
		}
		stock.Num--
		p.FriendGifts = &FriendGiftCounter{Day: now.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02"), Used: used + 1}
		return nil, []*proto.ItemDetail{stock.ItemDetail()}, 1
	}, false, func(before, after []byte) error {
		merged, e := mergeKnownPlayerDelta(stored[s.UserId], before, after)
		if e != nil {
			return e
		}
		return db.CommitFriendGift(s.UserId, other, previous, points, archived, stored[s.UserId], merged)
	})
	return changed, status
}
