package game

import (
	"encoding/json"

	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
	"gucooing/lolo/protocol/proto"
)

// privateChatFriend accepts protocol PlayerId (the local UserId), never an
// archived player_id or a visible UID. Captured profiles alone grant no access.
func (g *Game) privateChatFriend(s *model.Player, targetID uint32) (bool, error) {
	if targetID == 0 || targetID == s.UserId {
		return false, nil
	}
	for _, pair := range [][2]uint32{{s.UserId, targetID}, {targetID, s.UserId}} {
		blocked, err := db.IsUserBlack(pair[0], pair[1])
		if err != nil || blocked {
			return false, err
		}
	}
	// Explicit local friendships remain authoritative. Deletion removes their
	// native edges; imported evidence is only a fallback when no edge exists.
	count, err := db.GetIsFiend(s.UserId, targetID)
	if err != nil || count != 0 {
		return count != 0 && err == nil, err
	}
	if s.Progress == nil || s.Progress.SourceUID == 0 {
		return false, nil
	}
	var other *model.CapturedProgress
	if live := g.GetUser(targetID); live != nil {
		// Main-loop state includes a deletion/block not flushed to disk yet.
		other = live.Progress
	} else {
		raw, err := db.ReadOFGameBin(targetID)
		if err != nil || len(raw) == 0 {
			return false, err
		}
		var saved struct {
			Progress *model.CapturedProgress `json:"capturedProgress"`
		}
		if err = json.Unmarshal(raw, &saved); err != nil {
			return false, err
		}
		other = saved.Progress
	}
	if other == nil || other.SourceUID == 0 || other.SourceUID == s.Progress.SourceUID {
		return false, nil
	}
	// Both identities must belong to existing restored login accounts. In
	// particular, an old official player_id colliding with a local ID is not
	// proof of ownership and must not create or resolve a new account here.
	if db.RestoredUserID(s.Progress.SourceUID) != s.UserId || db.RestoredUserID(other.SourceUID) != targetID {
		return false, nil
	}
	return capturedChatFriendEvidence(s.Progress, other.SourceUID) &&
		capturedChatFriendEvidence(other, s.Progress.SourceUID), nil
}

func capturedChatFriendEvidence(progress *model.CapturedProgress, uid uint32) bool {
	if progress == nil || uid == 0 {
		return false
	}
	if status, overridden := progress.SocialOverrides[uid]; overridden && status != proto.FriendStatus_FriendStatus_Friend {
		return false
	}
	// A captured blacklist always vetoes the fallback, even if another captured
	// category still contains an older friend entry for the same UID.
	for _, row := range progress.SocialLists[uint32(proto.FriendListType_FriendListType_Black)].GetInfo() {
		if row.GetInfo().GetPlayerLabel() == uid {
			return false
		}
	}
	list := progress.SocialLists[uint32(proto.FriendListType_FriendListType_Friend)]
	if list.GetStatus() != proto.StatusCode_StatusCode_Ok {
		return false
	}
	for _, row := range list.GetInfo() {
		if row.GetInfo().GetPlayerLabel() == uid {
			return true
		}
	}
	return false
}
