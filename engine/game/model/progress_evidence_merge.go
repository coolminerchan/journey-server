package model

import (
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/protocol/proto"
	"sort"
)

func mergeAbyssEvidence(previous, incoming []byte) []byte {
	if len(incoming) == 0 {
		return previous
	}
	a, b := abyssSnapshot(previous), abyssSnapshot(incoming)
	if a.InProgressSeasonId == 0 {
		a.InProgressSeasonId = b.InProgressSeasonId
	}
	if a.AbyssInfo.PlayerId == 0 {
		a.AbyssInfo.PlayerId = b.AbyssInfo.PlayerId
	}
	for id, row := range b.AbyssInfo.SeasonInfo {
		old := a.AbyssInfo.SeasonInfo[id]
		if old == nil {
			a.AbyssInfo.SeasonInfo[id] = pb.Clone(row).(*proto.AbyssSeasonInfo)
			continue
		}
		if old.SeasonId == 0 && row.SeasonId != 0 {
			old.SeasonId = row.SeasonId
		}
		maps := []map[uint32]*proto.AbyssDungeonInfo{old.DungeonInfo, old.DungeonInfo50, old.DungeonInfo0}
		for mode, entries := range []map[uint32]*proto.AbyssDungeonInfo{row.DungeonInfo, row.DungeonInfo50, row.DungeonInfo0} {
			dst := maps[mode]
			if dst == nil {
				dst = map[uint32]*proto.AbyssDungeonInfo{}
			}
			for dungeon, value := range entries {
				prior := dst[dungeon]
				if prior == nil {
					dst[dungeon] = pb.Clone(value).(*proto.AbyssDungeonInfo)
				} else {
					if value.FinishTime > 0 && (prior.FinishTime == 0 || value.FinishTime < prior.FinishTime) {
						prior.FinishTime = value.FinishTime
						if len(value.AbyssTeams) > 0 {
							prior.AbyssTeams = pb.Clone(value).(*proto.AbyssDungeonInfo).AbyssTeams
						}
					}
					prior.IsChallenge = prior.IsChallenge || value.IsChallenge
					if len(prior.AbyssTeams) == 0 && len(value.AbyssTeams) > 0 {
						prior.AbyssTeams = pb.Clone(value).(*proto.AbyssDungeonInfo).AbyssTeams
					}
				}
			}
			maps[mode] = dst
		}
		old.DungeonInfo, old.DungeonInfo50, old.DungeonInfo0 = maps[0], maps[1], maps[2]
	}
	raw, _ := (pb.MarshalOptions{Deterministic: true}).Marshal(a)
	return raw
}
func mergeGachaEvidence(previous, incoming []byte) []byte {
	if len(incoming) == 0 {
		return previous
	}
	var a, b proto.GachaListRsp
	pb.Unmarshal(previous, &a)
	if pb.Unmarshal(incoming, &b) != nil || b.Status != 1 {
		return previous
	}
	a.Status = 1
	byID := map[uint32]*proto.GachaInfo{}
	for _, row := range a.Gachas {
		if row != nil {
			byID[row.GachaId] = pb.Clone(row).(*proto.GachaInfo)
		}
	}
	for _, row := range b.Gachas {
		if row == nil {
			continue
		}
		old := byID[row.GachaId]
		if old == nil || row.GachaTimes > old.GachaTimes {
			byID[row.GachaId] = pb.Clone(row).(*proto.GachaInfo)
		}
	}
	a.Gachas = nil
	ids := []uint32{}
	for id := range byID {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		a.Gachas = append(a.Gachas, byID[id])
	}
	raw, _ := pb.Marshal(&a)
	return raw
}
