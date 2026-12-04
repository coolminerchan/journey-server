package db

import (
	"errors"
	"gorm.io/gorm"
	"gucooing/lolo/protocol/proto"
	"math"
	"slices"
	"sort"
)

// Merge the immutable captured pages with this player's live draws. For equal
// timestamps live rows precede captured rows, ordered by descending SQL ID.
func GachaHistoryPage(user, page uint32, pools []uint32, archive []*proto.PlayerGachaRecord) ([]*proto.PlayerGachaRecord, uint32, error) {
	if db == nil || user == 0 || page == 0 || len(pools) == 0 {
		return nil, 0, errors.New("invalid gacha page")
	}
	sort.SliceStable(archive, func(i, j int) bool { return archive[i].GachaTime > archive[j].GachaTime })
	var result []*proto.PlayerGachaRecord
	var pages uint32
	err := db.Transaction(func(tx *gorm.DB) error {
		query := func() *gorm.DB { return tx.Model(&OFGachaRecord{}).Where("user_id = ? AND gacha_id IN ?", user, pools) }
		var local int64
		if err := query().Count(&local).Error; err != nil {
			return err
		}
		total := local + int64(len(archive))
		if total > int64(math.MaxUint32)*5 {
			return errors.New("gacha page count exceeds protocol")
		}
		pages = uint32((total + 4) / 5)
		start := int64(page-1) * 5
		if start >= total {
			return nil
		}
		// Return a window in descending order. Near the oldest records, scanning
		// the same index backwards avoids skipping almost the entire history.
		window := func(offset, limit int64, columns string) ([]OFGachaRecord, error) {
			size := min(limit, local-offset)
			if size <= 0 {
				return nil, nil
			}
			otherEnd := local - offset - size
			q := query().Select(columns).Limit(int(size))
			reverse := otherEnd < offset
			if reverse {
				q = q.Order("gacha_time ASC, id ASC").Offset(int(otherEnd))
			} else {
				q = q.Order("gacha_time DESC, id DESC").Offset(int(offset))
			}
			var rows []OFGachaRecord
			if err := q.Find(&rows).Error; err != nil {
				return nil, err
			}
			if reverse {
				slices.Reverse(rows)
			}
			return rows, nil
		}
		// Find the count of archived rows among the first start rows.
		low, high := max(int64(0), start-local), min(start, int64(len(archive)))
		for low < high {
			cut := (low + high) / 2
			native := start - cut
			rows, err := window(native-1, 1, "gacha_time")
			if err != nil {
				return err
			}
			if len(rows) != 1 {
				return errors.New("missing draw history boundary")
			}
			if archive[cut].GachaTime > rows[0].GachaTime {
				low = cut + 1
			} else {
				high = cut
			}
		}
		rows, err := window(start-low, 5, "*")
		if err != nil {
			return err
		}
		a, b := int(low), 0
		for len(result) < 5 && (a < len(archive) || b < len(rows)) {
			if b < len(rows) && (a == len(archive) || rows[b].GachaTime >= archive[a].GachaTime) {
				result = append(result, rows[b].PlayerGachaRecord())
				b++
			} else {
				result = append(result, archive[a])
				a++
			}
		}
		return nil
	})
	return result, pages, err
}
