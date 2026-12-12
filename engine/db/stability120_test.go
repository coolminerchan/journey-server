package db

import (
	"crypto/rand"
	"encoding/json"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestAuditCreatedAt(t *testing.T) {
	if err := NewDB(&Option{Type: Sqlite, Dsn: filepath.Join(t.TempDir(), "test.db"), MaxOpenConns: 1, PersistShardNum: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { StopPersist(); Close() })
	a, err := GetOFGameByUserId(1000001)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveOFGameBin(1000001, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	b, err := GetOFGameByUserId(1000001)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("game blob createdAt zero before=%v after=%v", a.CreatedAt.IsZero(), b.CreatedAt.IsZero())
	if !a.CreatedAt.Equal(b.CreatedAt) {
		t.Error("createdAt changed during ordinary save")
	}
}

func Test120FinalWrites(t *testing.T) {
	if err := NewDB(&Option{Type: Sqlite, Dsn: filepath.Join(t.TempDir(), "load.db"), MaxOpenConns: 1, PersistShardNum: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { StopPersist(); Close() })
	raw := make([]byte, 192*1024)
	if _, e := rand.Read(raw); e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(map[string][]byte{"fixture": raw})
	for _, n := range []int{32, 64} {
		var dur []int64
		begin := time.Now()
		for i := 1; i <= n; i++ {
			start := time.Now()
			if err := SaveOFGameBin(uint32(n*100+i), data); err != nil {
				t.Fatal(err)
			}
			dur = append(dur, time.Since(start).Microseconds())
		}
		elapsed := time.Since(begin)
		sort.Slice(dur, func(i, j int) bool { return dur[i] < dur[j] })
		for i := 1; i <= n; i++ {
			row, err := GetOFGameByUserId(uint32(n*100 + i))
			if err != nil || len(row.BinData) != len(data) {
				t.Fatal("incomplete write")
			}
		}
		t.Logf("sqlite N=%d bytes=%d total=%s p50=%dus p95=%dus", n, len(data), elapsed, dur[n/2], dur[n*95/100])
	}
}
