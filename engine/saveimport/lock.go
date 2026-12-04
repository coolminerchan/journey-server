package saveimport

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func LockDatabase(path string) (func(), error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	canonical, err = filepath.Abs(canonical)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(canonical+".instance.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockFile(f); err != nil {
		f.Close()
		return nil, errors.New("所选实例正在运行或另一个恢复操作正在执行")
	}
	return func() { unlockFile(f); f.Close() }, nil
}
func LockConfiguredDatabase(instance string) (func(), error) {
	raw, err := os.ReadFile(filepath.Join(instance, "config.json"))
	if err != nil {
		return nil, err
	}
	var c struct {
		DB struct {
			Type string `json:"dbType"`
			DSN  string `json:"dsn"`
		}
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.DB.Type != "sqlite" {
		return func() {}, nil
	}
	dsn := c.DB.DSN
	if !filepath.IsAbs(strings.Split(dsn, "?")[0]) {
		dsn = filepath.Join(instance, strings.Split(dsn, "?")[0])
	}
	return LockRuntimeDatabase(c.DB.Type, dsn)
}

func LockRuntimeDatabase(kind, dsn string) (func(), error) {
	if kind != "sqlite" || dsn == ":memory:" {
		return func() {}, nil
	}
	path := strings.Split(dsn, "?")[0]
	if strings.HasPrefix(dsn, "file:") {
		u, err := url.Parse(dsn)
		if err != nil {
			return nil, err
		}
		path = u.Path
		if path == "" {
			path = u.Opaque
		}
		if path == ":memory:" {
			return func() {}, nil
		}
	}
	if path == "" {
		return nil, errors.New("数据库文件路径为空")
	}
	if !filepath.IsAbs(path) {
		var err error
		path, err = filepath.Abs(path)
		if err != nil {
			return nil, err
		}
	}
	// Fresh installations create the parent/database during normal initialization.
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	return LockDatabase(path)
}
