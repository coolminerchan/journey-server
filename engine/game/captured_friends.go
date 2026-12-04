package game

import (
	"sort"

	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
)

// Captured contacts are scoped to their owner's save. An offline profile does
// not create a login account, online avatar, reciprocal friendship or home.
func (g *Game) capturedFriendProfile(row *proto.FriendBriefInfo) *proto.FriendBriefInfo {
	copy := pb.Clone(row).(*proto.FriendBriefInfo)
	uid := copy.Info.PlayerLabel
	copy.Info.PlayerId, copy.Info.IsOnline = uid, false
	if localID := db.RestoredUserID(uid); localID != 0 {
		if basic, ok := db.GetGameBasic(localID); ok {
			copy.Info = g.PlayerBriefInfo(basic)
		}
	}
	return copy
}

func (g *Game) capturedFriend(s *model.Player, reference uint32) (*proto.FriendBriefInfo, proto.FriendStatus) {
	if s.Progress == nil {
		return nil, proto.FriendStatus_FriendStatus_None
	}
	for _, kind := range []uint32{3, 2, 1, 0} {
		list := s.Progress.SocialLists[kind]
		for _, row := range list.GetInfo() {
			if row == nil || row.Info == nil {
				continue
			}
			copy := g.capturedFriendProfile(row)
			if copy.Info.PlayerLabel != reference && copy.Info.PlayerId != reference {
				continue
			}
			status := proto.FriendStatus(kind)
			if override, ok := s.Progress.SocialOverrides[row.Info.PlayerLabel]; ok {
				status = override
			}
			return copy, status
		}
	}
	// Older unclassified captures can still supply a searchable profile. They
	// are not silently promoted from an unknown list to confirmed friendships.
	if row := s.Progress.Contacts[reference]; row != nil && row.Info != nil {
		return g.capturedFriendProfile(row), proto.FriendStatus_FriendStatus_None
	}
	return nil, proto.FriendStatus_FriendStatus_None
}

func (g *Game) appendCapturedFriends(s *model.Player, kind proto.FriendListType, rsp *proto.FriendRsp) {
	if s.Progress == nil {
		return
	}
	seen := map[uint32]bool{}
	for _, row := range rsp.Info {
		if row != nil && row.Info != nil {
			seen[row.Info.PlayerLabel] = true
		}
	}
	observed := map[uint32]*proto.FriendBriefInfo{}
	for _, listType := range []uint32{0, 1, 2, 3} {
		for _, row := range s.Progress.SocialLists[listType].GetInfo() {
			if row == nil || row.Info == nil || row.Info.PlayerLabel == s.PlayerLabel() {
				continue
			}
			status := proto.FriendStatus(listType)
			if override, ok := s.Progress.SocialOverrides[row.Info.PlayerLabel]; ok {
				status = override
			}
			if status == proto.FriendStatus_FriendStatus_None || kind != 0 && int32(status) != int32(kind) {
				continue
			}
			if !seen[row.Info.PlayerLabel] {
				observed[row.Info.PlayerLabel] = row
			}
		}
	}
	ids := make([]uint32, 0, len(observed))
	for uid := range observed {
		ids = append(ids, uid)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, uid := range ids {
		rsp.Info = append(rsp.Info, g.capturedFriendProfile(observed[uid]))
	}
}

func setCapturedFriendStatus(s *model.Player, uid uint32, status proto.FriendStatus) {
	if s.Progress.SocialOverrides == nil {
		s.Progress.SocialOverrides = map[uint32]proto.FriendStatus{}
	}
	s.Progress.SocialOverrides[uid] = status
}
