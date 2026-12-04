package saveimport

import (
	"errors"
	"gucooing/lolo/db"
	"os"
	"path/filepath"
)

// InitializeDatabase creates only the native schema. It never starts listeners,
// creates a player, or resets an existing save.
func InitializeDatabase(filename string) (any, error) {
	if filename == "" {
		return nil, errors.New("请选择单机存档路径")
	}
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	if stat, e := os.Lstat(absolute); e == nil && (!stat.Mode().IsRegular() || stat.Size() > 0) {
		existing, e := openDB(absolute, "ro")
		if e != nil {
			return nil, e
		}
		defer existing.Close()
		var count int
		if e = existing.QueryRow("SELECT count(*) FROM of_user").Scan(&count); e != nil {
			return nil, errors.New("已有文件不是兼容的游戏存档")
		}
		return map[string]any{"initialized": true, "created": false}, nil
	} else if e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	unlock, err := LockRuntimeDatabase("sqlite", absolute)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err = db.NewDB(&db.Option{Type: db.Sqlite, Dsn: filepath.ToSlash(absolute), MaxIdleConns: 1, MaxOpenConns: 1, PersistShardNum: 1, PersistBufSize: 8}); err != nil {
		return nil, err
	}
	if err = db.Close(); err != nil {
		return nil, err
	}
	return map[string]any{"initialized": true, "created": true}, nil
}
