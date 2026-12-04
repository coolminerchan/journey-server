package game

import (
	"errors"
	"gucooing/lolo/db"
	"gucooing/lolo/game/model"
)

func (s *SceneInfo) getPublicSceneChannel(label uint32) (*ChannelInfo, error) {
	storage, e := db.PublicChannelStorage(label)
	if e != nil {
		return nil, e
	}
	list := s.getAllSceneChannel()
	if old := list[storage]; old != nil {
		if old.channelType != model.ChannelTypePublic || old.publicLabel() != label {
			return nil, errors.New("public channel namespace collision")
		}
		return old, nil
	}
	ch := s.newChannelInfoWithLabel(storage, model.ChannelTypePublic, label)
	list[storage] = ch
	return ch, nil
}

func (c *ChannelInfo) publicLabel() uint32 {
	if c.ChannelLabel != 0 {
		return c.ChannelLabel
	}
	// Legacy in-memory small public rooms used their storage ID as the label.
	if c.channelType == model.ChannelTypePublic && c.ChannelId <= 99999 {
		return c.ChannelId
	}
	return 0
}
func (s *SceneInfo) getPrivateSceneChannel(owner uint32) (*ChannelInfo, error) {
	if _, registered, e := db.PublicChannelLabel(owner); e != nil {
		return nil, e
	} else if registered {
		return nil, errors.New("private owner collides with registered public storage")
	}
	if old := s.getAllSceneChannel()[owner]; old != nil {
		if old.channelType != model.ChannelTypePrivate {
			return nil, errors.New("private owner collides with public room")
		}
		return old, nil
	}
	if s.SceneId == 9999 && model.ArchivedGardenOwner(owner) != 0 || owner >= model.PrivateChannelStart && db.IsUserExists(owner) {
		ch := s.newChannelInfo(owner, model.ChannelTypePrivate)
		s.allChannel[owner] = ch
		return ch, nil
	}
	return nil, errors.New("private channel owner unavailable")
}

func (g *Game) requestedSceneChannel(s *SceneInfo, current *ChannelInfo, numericLabel uint32, explicitTarget bool, privateOrTargetKey uint32) (*ChannelInfo, error) {
	if !explicitTarget {
		if numericLabel != 0 {
			if s.SceneId == 9999 {
				// The original "enter space" GUI uses ChannelLabel=owner and
				// TargetPlayerLabel=0, just like numeric entry. Keep that proven
				// private-home contract here; only ordinary-world numeric input
				// has an unambiguous public namespace.
				if numericLabel > 2147483647 {
					return nil, errors.New("home channel label outside client range")
				}
				if archived := model.ArchivedGardenChannel(numericLabel); archived != 0 {
					return s.getPrivateSceneChannel(archived)
				}
				if owner := g.resolvePlayerLabel(numericLabel); owner >= model.PrivateChannelStart {
					return s.getPrivateSceneChannel(owner)
				}
				if numericLabel > 99999 {
					return nil, errors.New("unknown home owner")
				}
			}
			return s.getPublicSceneChannel(numericLabel)
		}
		if current != nil && current.channelType == model.ChannelTypePublic {
			return s.getPublicSceneChannel(current.publicLabel())
		}
		if current != nil {
			return s.getPrivateSceneChannel(current.ChannelId)
		}
		return nil, errors.New("current channel unavailable")
	}
	// A friend teleport follows its already resolved current namespace, never
	// reinterpreting an opaque public storage slot as an account ID.
	if current != nil && current.channelType == model.ChannelTypePublic {
		return s.getPublicSceneChannel(current.publicLabel())
	}
	return s.getPrivateSceneChannel(privateOrTargetKey)
}
