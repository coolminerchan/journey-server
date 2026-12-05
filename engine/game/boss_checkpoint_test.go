package game

import (
	"testing"

	"gucooing/lolo/protocol/proto"
)

func TestFinishingHitNeedsMatchingBossCheckpoint(t *testing.T) {
	checkpoint := func(id, hp uint32) *proto.BossRushStageBattleInfo {
		return &proto.BossRushStageBattleInfo{StageIndex: 1, Monsters: []*proto.MonsterInfo{{MonsterId: id, RemainHp: hp}}}
	}
	alive, final := checkpoint(7, 40), checkpoint(7, 0)
	if !finishedBossCheckpoint(alive, final) {
		t.Fatal("expected a matching final defeat")
	}
	for _, next := range []*proto.BossRushStageBattleInfo{nil, checkpoint(8, 0), checkpoint(7, 1), {Monsters: final.Monsters}} {
		if finishedBossCheckpoint(alive, next) {
			t.Fatal("accepted a missing, mismatched or incomplete checkpoint")
		}
	}
	if finishedBossCheckpoint(nil, final) || finishedBossCheckpoint(final, final) {
		t.Fatal("no evidence for a new defeat")
	}
}
