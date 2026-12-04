package game

import (
	"gucooing/lolo/game/model"
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/proto"
	"slices"
	"time"
)

func delegateQuestAvailable(s *model.Player, id uint32, now time.Time) bool {
	for _, offer := range gdconf.GetDelegateQuestOffers(id) {
		row, npc := offer.Rule, offer.NPC
		if row == nil || npc == nil || row.LimitLevel < 0 || progressLevel(s) < uint32(row.LimitLevel) {
			continue
		}
		valid := true
		for _, value := range []struct {
			text    string
			closing bool
		}{{npc.OpeningTime, false}, {npc.ClosingTime, true}} {
			if value.text == "" {
				continue
			}
			at, err := time.ParseInLocation("2006-01-02 15:04:05", value.text, time.FixedZone("Game", 8*3600))
			if err != nil || (!value.closing && now.Before(at)) || (value.closing && !now.Before(at)) {
				valid = false
			}
		}
		if row.UnlockSceneID < 0 || (row.UnlockSceneID > 0 && !s.CanEnterScene(uint32(row.UnlockSceneID))) {
			valid = false
		}
		for _, previous := range row.BeforeID {
			if previous <= 0 || !questFinished(s, uint32(previous)) {
				valid = false
			}
		}
		if row.QuestUnlockShow < 0 || (row.QuestUnlockShow > 0 && !questFinished(s, uint32(row.QuestUnlockShow))) {
			valid = false
		}
		if valid {
			return true
		}
	}
	return false
}

// Only committed positive results call this helper. Inventory possession,
// buying the target, reading a list and failed/replayed actions do not count.
// Their enclosing action receipt and snapshot already enforce exactly once.
func delegateGains(s *model.Player, kind int32, counts map[uint32]uint32, changed map[uint32]bool) ([]*proto.ItemDetail, []*proto.ItemDetail, proto.StatusCode) {
	ids := make([]uint32, 0, len(counts))
	for id, n := range counts {
		if id > 0 && n > 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	var items, notice []*proto.ItemDetail
	for _, id := range ids {
		a, b, code := applyQuestEvent(s, questEvent{Kind: kind, Param: id, Amount: counts[id]}, changed)
		if code != 1 {
			return nil, nil, code
		}
		items = append(items, a...)
		notice = append(notice, b...)
	}
	return items, notice, proto.StatusCode_StatusCode_Ok
}
