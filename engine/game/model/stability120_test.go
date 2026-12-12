package model

import (
	"gucooing/lolo/protocol/proto"
	"sort"
	"testing"
	"time"
)

func TestAuditDailyDigest(t *testing.T) {
	now := time.Now()
	for _, n := range []int{10, 1000, 5000} {
		p := &Player{DailyQuests: &DailyQuestProgress{Rounds: map[uint64]*DailyQuestRound{}}}
		for i := 1; i <= n; i++ {
			k := uint64(i)
			p.DailyQuests.Rounds[k] = &DailyQuestRound{ID: k, Quest: &proto.Quest{QuestId: 500101, Status: 3, Conditions: []*proto.Condition{{ConditionId: 123, Status: 3}}}, CompletedHere: true, Paid: true, Created: now.Unix() - int64(n-i)*3600, PaidAt: now.Unix() - int64(n-i)*3600 + 30}
		}
		ref := p.DailyQuestDigestAt(now)
		var ms []float64
		for rep := 0; rep < 5; rep++ {
			start := time.Now()
			for i := 0; i < 32; i++ {
				if p.DailyQuestDigestAt(now) != ref {
					t.Fatal("unstable digest")
				}
			}
			ms = append(ms, float64(time.Since(start).Microseconds())/1000)
		}
		sort.Float64s(ms)
		t.Logf("rounds=%d digest x32 median=%.3f ms all=%v", n, ms[2], ms)
	}
}

func Test120ReceiptCompaction(t *testing.T) {
	p := &DailyQuestProgress{Rounds: map[uint64]*DailyQuestRound{}, Slots: []uint64{1, 501}}
	for i := uint64(1); i <= 501; i++ {
		p.Rounds[i] = &DailyQuestRound{ID: i, Quest: &proto.Quest{QuestId: 500101, Status: 3}, Paid: i != 77}
	}
	p.compactSettled()
	if len(p.PaidHistory) != 498 || p.Rounds[77] == nil || p.Rounds[501] == nil || p.Rounds[1] == nil {
		t.Fatal("bad receipt pruning")
	}
	p.compactSettled()
	if len(p.PaidHistory) != 498 {
		t.Fatal("not idempotent")
	}
}
