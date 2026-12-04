package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/db"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"strconv"
)

func photoPrice(v []string) (uint32, int64, bool) {
	id, e := strconv.ParseUint(v[0], 10, 32)
	n, f := strconv.ParseInt(v[1], 10, 64)
	return uint32(id), n, e == nil && f == nil && id > 0 && n > 0
}
func (s *Player) SavePhotoEdit(original *proto.PhotoDetailInfo, labels *[3]string, source *proto.PhotoShareOutfit, destination uint32) ([]*proto.ItemDetail, proto.StatusCode) {
	key := "PhotoWall_CopyDye_Currency"
	if labels != nil {
		key = "PhotoWall_ChangeTitle_Currency"
	}
	cfg := gdconf.GetGlobalConfigConfigure(key)
	if cfg == nil || len(cfg.Values) != 2 {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	var coin uint32
	var qty int64
	var ok bool
	coin, qty, ok = photoPrice(cfg.Values)
	if !ok {
		return nil, proto.StatusCode_StatusCode_CfgNotFound
	}
	stored, e := db.ReadAtomicPlayerSnapshots(s.UserId)
	if e != nil {
		return nil, proto.StatusCode_StatusCode_SysErr
	}
	_, items, code := s.rewardSnapshotWithCommit(func(p *Player) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
		var fashion *ItemFashionInfo
		if labels == nil {
			if source == nil || source.DyeSchemes == nil {
				return nil, nil, 3
			}
			fashion = p.OwnedDyeOutfit(source.OutfitId)
			if fashion == nil || !fashion.GetDyeScheme(destination).GetUnlocked() {
				return nil, nil, proto.StatusCode_StatusCode_OutfitSchemeIndexNotUnlock
			}
		}
		_, changes, code := p.LifeTransaction(map[uint32]int64{coin: qty}, nil, nil)
		if code != 1 {
			return nil, nil, code
		}
		if fashion != nil {
			scheme := fashion.GetDyeScheme(destination)
			scheme.Colors = nil
			for _, c := range source.DyeSchemes.Colors {
				if c == nil || c.Pos >= 5 || max(c.Red, c.Green, c.Blue) > 255 {
					return nil, nil, 3
				}
				scheme.SetColor(pb.Clone(c).(*proto.PosColor))
			}
			changes = append(changes, fashion.ItemDetail())
		}
		return nil, changes, 1
	}, false, func(before, after []byte) error {
		merged, e := mergeKnownPlayerDelta(stored[s.UserId], before, after)
		if e != nil {
			return e
		}
		return db.CommitPhotoChange(s.UserId, original, labels, stored[s.UserId], merged)
	})
	return items, code
}
