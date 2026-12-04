package model

import (
	"encoding/json"
	"errors"
	"gucooing/lolo/protocol/proto"
	"os"
	"sort"
	"sync/atomic"
)

type ArchivedGarden struct {
	Owner     uint32           `json:"owner"`
	Name      string           `json:"name"`
	ChannelID uint32           `json:"channel_id"`
	SHA256    string           `json:"sha256"`
	Garden    *SceneGardenData `json:"garden"`
}
type ArchivedGardenLibrary struct {
	Schema  int               `json:"schema"`
	Gardens []*ArchivedGarden `json:"gardens"`
}

var archivedGardens atomic.Pointer[ArchivedGardenLibrary]

// The supported client performs a checked UInt32 -> Int32 conversion when
// applying scene IDs to its player model. Keep archive channels in that range.
const ArchivedGardenChannelStart uint32 = 1500000000
const ArchivedGardenChannelEnd uint32 = 1999999999
const legacyArchivedGardenChannelStart uint32 = 4000000000

func ReadArchivedGardens(path string) (*ArchivedGardenLibrary, error) {
	lib := &ArchivedGardenLibrary{Schema: 1, Gardens: []*ArchivedGarden{}}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return lib, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return nil, errors.New("家园收藏文件大小无效")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, lib) != nil || lib.Schema != 1 || len(lib.Gardens) > 1000 {
		return nil, errors.New("家园收藏格式无效")
	}
	owners, channels := map[uint32]bool{}, map[uint32]bool{}
	for _, row := range lib.Gardens {
		if row == nil || row.Owner == 0 || row.Owner > 2147483647 ||
			!(row.ChannelID >= ArchivedGardenChannelStart && row.ChannelID <= ArchivedGardenChannelEnd || row.ChannelID >= legacyArchivedGardenChannelStart) || row.Garden == nil || row.Garden.SceneId != 9999 ||
			owners[row.Owner] || channels[row.ChannelID] || len(row.Garden.GardenFurnitureInfoMap) > 20000 {
			return nil, errors.New("家园收藏归属或布局无效")
		}
		owners[row.Owner], channels[row.ChannelID] = true, true
	}
	// Accept earlier libraries and normalize only their routing identifiers.
	// Loading does not rewrite the original file or any furniture snapshots.
	legacy := []*ArchivedGarden{}
	for _, row := range lib.Gardens {
		if row.ChannelID >= legacyArchivedGardenChannelStart {
			legacy = append(legacy, row)
		}
	}
	sort.Slice(legacy, func(i, j int) bool { return legacy[i].Owner < legacy[j].Owner })
	next := ArchivedGardenChannelStart
	for _, row := range legacy {
		for channels[next] && next <= ArchivedGardenChannelEnd {
			next++
		}
		if next > ArchivedGardenChannelEnd {
			return nil, errors.New("家园收藏房间编号已用完")
		}
		row.ChannelID, row.Garden.UserId = next, next
		channels[next] = true
	}
	return lib, nil
}
func LoadArchivedGardens(path string) error {
	lib, err := ReadArchivedGardens(path)
	if err != nil {
		archivedGardens.Store(nil)
		return err
	}
	archivedGardens.Store(lib)
	return nil
}
func ArchivedGardenChannel(owner uint32) uint32 {
	if lib := archivedGardens.Load(); lib != nil {
		for _, row := range lib.Gardens {
			if row.Owner == owner {
				return row.ChannelID
			}
		}
	}
	return 0
}

// A saved-home search result is a directory entry, not an online player or a
// fabricated friendship. Its visible UID also works in the visit request.
func ArchivedGardenBrief(owner uint32) *proto.PlayerBriefInfo {
	if lib := archivedGardens.Load(); lib != nil {
		for _, row := range lib.Gardens {
			if row.Owner == owner {
				return &proto.PlayerBriefInfo{PlayerId: owner, PlayerLabel: owner,
					NickName: row.Name, Sign: "已收藏的家园", GardenLikeNum: row.Garden.LikesNum}
			}
		}
	}
	return nil
}
func ArchivedGardenOwner(channel uint32) uint32 {
	if lib := archivedGardens.Load(); lib != nil {
		for _, row := range lib.Gardens {
			if row.ChannelID == channel {
				return row.Owner
			}
		}
	}
	return 0
}
func ArchivedGardenScene(channel uint32) *SceneGardenData {
	if lib := archivedGardens.Load(); lib != nil {
		for _, row := range lib.Gardens {
			if row.ChannelID == channel {
				encoded, _ := json.Marshal(row.Garden)
				var garden SceneGardenData
				if json.Unmarshal(encoded, &garden) != nil {
					return nil
				}
				garden.ReadOnly, garden.IsOpen, garden.UserId = true, true, channel
				garden.Password, garden.PasswordExpireTime = "", 0
				garden.OtherPlayerFurnitureInfoMap = make(map[uint32]*FurnitureDetailsInfo)
				return &garden
			}
		}
	}
	return nil
}
