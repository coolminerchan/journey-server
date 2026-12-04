package game

import "gucooing/lolo/db"
import "gucooing/lolo/game/model"

func (g *Game) playerLabel(userID uint32) uint32 {
	if player := g.GetUser(userID); player != nil {
		return player.PlayerLabel()
	}
	return db.RestoredPlayerLabel(userID)
}

// Label fields and UID searches accept a restored visible UID. Internal IDs
// remain valid for legacy clients and are never rebound or rewritten.
func (g *Game) resolvePlayerLabel(label uint32) uint32 {
	if label == 0 {
		return 0
	}
	for _, player := range g.userMap {
		if player.Progress != nil && player.Progress.SourceUID == label {
			return player.UserId
		}
	}
	return db.ResolveRestoredPlayerLabel(label)
}

// Every account-owned private channel displays its UID in every map. Public
// channel numbers and every channel's internal storage key remain unchanged.
func (g *Game) channelLabel(sceneID, channelID uint32) uint32 {
	if g.wordInfo != nil {
		if scene := g.wordInfo.allScene[sceneID]; scene != nil {
			if ch := scene.allChannel[channelID]; ch != nil && ch.ChannelLabel != 0 {
				return ch.ChannelLabel
			}
		}
	}
	if sceneID == 9999 {
		if owner := model.ArchivedGardenOwner(channelID); owner != 0 {
			return owner
		}
	}
	if channelID >= model.PrivateChannelStart {
		return g.playerLabel(channelID)
	}
	return channelID
}
