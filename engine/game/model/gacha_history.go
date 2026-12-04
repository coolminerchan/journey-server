package model

import (
	"crypto/sha256"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
	"sort"
)

// An exact source page is idempotent; entries inside a page are a multiset.
// In particular two identical SR draws in the same second remain two draws.
func (s *Player) CapturedGachaRecords(pool uint32) []*proto.PlayerGachaRecord {
	pages := s.GameplayState().GachaRecords
	identities := gdconf.GachaHistoryIDs(pool)
	byPage := map[string]CapturedGachaPage{}
	unknown := []CapturedGachaPage{}
	seen := map[string]bool{}
	for _, page := range pages {
		bodyKey := fmt.Sprintf("%x", sha256.Sum256(page.Raw))
		if seen[bodyKey] {
			continue
		}
		seen[bodyKey] = true
		var body proto.GachaRecordRsp
		if pb.Unmarshal(page.Raw, &body) != nil || body.Status != 1 {
			continue
		}
		if body.GachaId != 0 && body.Page != 0 {
			key := fmt.Sprintf("%d:%d", body.GachaId, body.Page)
			byPage[key] = page
		} else {
			unknown = append(unknown, page)
		}
	}
	keys := []string{}
	for key := range byPage {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		unknown = append(unknown, byPage[key])
	}
	out := []*proto.PlayerGachaRecord{}
	for _, page := range unknown {
		var body proto.GachaRecordRsp
		pb.Unmarshal(page.Raw, &body)
		for _, row := range body.Records {
			if row != nil && slices.Contains(identities, row.GachaId) {
				out = append(out, pb.Clone(row).(*proto.PlayerGachaRecord))
			}
		}
	}
	return out
}
