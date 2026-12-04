package db

import (
	"bytes"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sort"
	"time"
)

type PlayerSnapshotChange struct {
	UserID        uint32
	Before, After []byte
	Level, Exp    *uint32
}

// Called from the game loop. Drain both normal save shards before reading or
// committing a shared operation; never nest persistence jobs across shards.
func ReadAtomicPlayerSnapshots(ids ...uint32) (map[uint32][]byte, error) {
	if db == nil || len(ids) < 1 || len(ids) > 16 {
		return nil, errors.New("invalid player snapshot request")
	}
	out := map[uint32][]byte{}
	for _, id := range ids {
		if id == 0 {
			return nil, errors.New("invalid player")
		}
		if _, ok := out[id]; ok {
			return nil, errors.New("duplicate player")
		}
		if e := PersistAndWait(id, func() error { return nil }); e != nil {
			return nil, e
		}
		raw, e := ReadOFGameBin(id)
		if e != nil {
			return nil, e
		}
		if len(raw) == 0 {
			return nil, errors.New("player save not found")
		}
		out[id] = raw
	}
	return out, nil
}
func CommitAtomicPlayerSnapshots(changes []PlayerSnapshotChange) error {
	if db == nil || len(changes) < 1 || len(changes) > 16 {
		return errors.New("invalid shared snapshot")
	}
	rows := append([]PlayerSnapshotChange{}, changes...)
	sort.Slice(rows, func(i, j int) bool { return rows[i].UserID < rows[j].UserID })
	for i, row := range rows {
		if row.UserID == 0 || len(row.Before) == 0 || len(row.After) == 0 || i > 0 && row.UserID == rows[i-1].UserID {
			return errors.New("invalid shared snapshot member")
		}
		if e := PersistAndWait(row.UserID, func() error { return nil }); e != nil {
			return e
		}
	}
	err := PersistAndWait(rows[0].UserID, func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			for _, row := range rows {
				var stored OFGame
				if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", row.UserID).Take(&stored).Error; e != nil {
					return e
				}
				if !bytes.Equal(stored.BinData, row.Before) {
					return errors.New("shared snapshot changed; retry from current saves")
				}
			}
			for _, row := range rows {
				r := tx.Model(&OFGame{}).Where("user_id = ?", row.UserID).Updates(map[string]any{"bin_data": GzipBin(row.After), "updated_at": time.Now()})
				if r.Error != nil {
					return r.Error
				}
				if r.RowsAffected != 1 {
					return errors.New("shared snapshot player disappeared")
				}
				if row.Level != nil || row.Exp != nil {
					if row.Level == nil || row.Exp == nil || *row.Level == 0 {
						return errors.New("invalid shared level snapshot")
					}
					r = tx.Model(&OFGameBasic{}).Where("user_id = ?", row.UserID).Updates(map[string]any{"level": *row.Level, "exp": *row.Exp})
					if r.Error != nil {
						return r.Error
					}
					if r.RowsAffected != 1 {
						var basic OFGameBasic
						if e := tx.Where("user_id = ?", row.UserID).Take(&basic).Error; e != nil {
							return e
						}
						if basic.Level != *row.Level || basic.Exp != *row.Exp {
							return errors.New("shared level owner not found")
						}
					}
				}
			}
			return nil
		})
	})
	if err == nil {
		for _, row := range rows {
			if row.Level != nil {
				basicCache.Del(row.UserID)
			}
		}
	}
	return err
}
