package game

import (
	"errors"
	"gucooing/lolo/protocol/excel"
	"math"
	"time"
)

// The observed OpenRefresh response is open-time + RefreshTime seconds, in
// milliseconds, not a daily wall-clock hour. Only the single-interval contract
// is known; do not guess a rule for malformed or multiple intervals.
func collectionChestRefreshAt(row *excel.CollectionTreasureBoxConfigure, now time.Time) (int64, error) {
	if row == nil || row.NewRefreshType != 3 {
		return 0, nil
	}
	if len(row.RefreshTime) != 1 || row.RefreshTime[0] <= 0 || now.UnixMilli() > math.MaxInt64-int64(row.RefreshTime[0])*1000 {
		return 0, errors.New("固定箱刷新间隔配置无效")
	}
	return now.UnixMilli() + int64(row.RefreshTime[0])*1000, nil
}
