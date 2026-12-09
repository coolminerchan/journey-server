package model

import (
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/pkg/upgradematerials"
	"gucooing/lolo/protocol/proto"
	"time"
)

func (s *Player) ClaimMailAttachments(rows []*db.OFMail, now time.Time) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	if len(rows) == 0 || len(rows) > 1000 {
		return nil, nil, proto.StatusCode_StatusCode_MailNoReward
	}
	var ids []uint32
	var rewards []LifeBalance
	for _, row := range rows {
		if row == nil || row.UserID != s.UserId || row.Deleted || row.Claimed || row.ExpiresAt <= now.Unix() {
			return nil, nil, proto.StatusCode_StatusCode_MailNotExist
		}
		awards, err := row.Awards()
		if err != nil {
			return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
		}
		ids = append(ids, row.ID)
		for _, award := range awards {
			item := gdconf.GetItemConfigure(award.ItemID)
			material, isMaterial := upgradematerials.Lookup(award.ItemID)
			legacy := upgradematerials.LegacyStarToken(award.ItemID) && item.GetNewBagItemTag() == 4
			ticket := award.ItemID == 6044 && item.GetNewBagItemTag() == 12
			badge := row.IsWelcomeBadgeAward(award) && item.GetNewBagItemTag() == int32(proto.EBagItemTag_EBagItemTag_Badge)
			if item == nil || (item.NewBagItemTag != int32(proto.EBagItemTag_EBagItemTag_Currency) && !legacy && !ticket && !badge && (!isMaterial || material.Tag != item.NewBagItemTag)) {
				return nil, nil, proto.StatusCode_StatusCode_CfgNotFound
			}
			rewards = append(rewards, LifeBalance{ID: award.ItemID, Count: award.Num, Tag: proto.EBagItemTag(item.NewBagItemTag), Unique: badge})
		}
	}
	return s.rewardSnapshotWithCommit(func(shadow *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		if shadow.MailClaimRevision > ^uint64(0)-uint64(len(ids)) {
			return nil, nil, proto.StatusCode_StatusCode_SysErr
		}
		shadow.MailClaimRevision += uint64(len(ids))
		return shadow.LifeTransaction(nil, rewards, func() {})
	}, false, func(before, after []byte) error {
		return db.CommitMailRewardSnapshot(s.UserId, ids, before, after, now)
	})
}
