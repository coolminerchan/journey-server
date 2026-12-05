package gdconf

import (
	"testing"
	"time"

	"gucooing/lolo/protocol/excel"
	"gucooing/lolo/protocol/proto"
)

func TestLimitedGachaUsesChinaOpeningTimeAndRetainsHistory(t *testing.T) {
	row := &excel.GachaInfoConfigure{NewUIGachaType: int32(proto.EUIGachaType_EUIGachaType_Limit), OpeningTime: "2026-12-10 00:00:00", ClosingTime: "2026-12-31 23:59:59"}
	start := time.Date(2026, 12, 9, 16, 0, 0, 0, time.UTC)
	if isOpenGachaAt(row, start.Add(-time.Second)) || !isOpenGachaAt(row, start) || !isOpenGachaAt(row, start.AddDate(0, 3, 0)) {
		t.Fatal("wrong release boundary or missing historical pool")
	}
}
