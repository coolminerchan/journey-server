package game

import (
	"math"
	"testing"
)

func TestAutoSelectExperienceSlots(t *testing.T) {
	ids := []string{"190", "191", "192"}
	costs, gain, ok := levelMaterialCosts(ids, []int64{0, 2, 0})
	if !ok || len(costs) != 2 || costs[191] != 2 || gain != 10000 || costs[101] != 200 {
		t.Fatalf("unexpected costs %v, xp %d", costs, gain)
	}
	for _, r := range [][]int64{nil, {0, 0, 0}, {0, -1}, {0, 0, 0, 1}, {math.MaxInt64}} {
		if _, _, ok := levelMaterialCosts(ids, r); ok {
			t.Fatalf("accepted %v", r)
		}
	}
}
