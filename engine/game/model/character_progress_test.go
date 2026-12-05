package model

import (
	"gucooing/lolo/gdconf"
	"gucooing/lolo/protocol/excel"
	"testing"
)

func TestImportedCharacterCap(t *testing.T) {
	conf := &gdconf.CharacterAllInfo{}
	caps := []int32{20, 40, 60, 70, 80, 90, 100}
	for i := 1; i < len(caps); i++ {
		conf.LevelRules = append(conf.LevelRules, &excel.CharacterLevelRuleInfo{TopLevel: caps[i-1], TopMaxLevel: caps[i]})
	}
	for _, v := range []struct{ level, cap, stage, wantCap, wantStage uint32 }{
		{1, 0, 0, 20, 0}, {19, 20, 0, 20, 0}, {1, 20, 4, 80, 4}, {20, 40, 0, 40, 1}, {90, 90, 0, 90, 5}, {90, 40, 1, 90, 5}, {90, 100, 0, 100, 6}, {100, 100, 6, 100, 6},
	} {
		c := CharacterInfo{Level: v.level, MaxLevel: v.cap, BreakLevel: v.stage}
		for i := 0; i < 2; i++ {
			c.reconcileLevelCap(conf)
			if c.Level != v.level || c.MaxLevel != v.wantCap || c.BreakLevel != v.wantStage {
				t.Fatalf("%+v: level %d, cap %d, stage %d", v, c.Level, c.MaxLevel, c.BreakLevel)
			}
		}
	}
}
