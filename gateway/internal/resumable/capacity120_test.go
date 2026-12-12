package resumable

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"testing"
	"time"
)

func TestCapacityRecovery(t *testing.T) {
	m, e := NewServer(context.Background(), ServerOptions{Gateway: "127.0.0.1:12345", Grace: 50 * time.Millisecond, Verify: func(string, string) bool { return false }, GameTicket: func(string) (string, error) { return "", nil }})
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	var s *serverSession
	for i := 0; i < 64; i++ {
		s, e = m.create(fmt.Sprint(i))
		if e != nil {
			t.Fatal(e)
		}
	}
	if _, e = m.create("more"); e == nil {
		t.Fatal("limit ignored")
	}
	s.detach(nil, 0)
	for i := 0; i < 100; i++ {
		_, waiting, capacity, rejected := m.Snapshot()
		if waiting == 63 && capacity == 64 && rejected == 1 {
			if _, e = m.create("next"); e != nil {
				t.Fatal(e)
			}
			return
		}
		time.Sleep(time.Millisecond * 10)
	}
	t.Fatal("slot not released")
}
func TestCapacity120Timings(t *testing.T) {
	for _, n := range []int{32, 64} {
		m, e := NewServer(context.Background(), ServerOptions{Gateway: "127.0.0.1:12345", Grace: time.Minute, Verify: func(string, string) bool { return false }, GameTicket: func(string) (string, error) { return "", nil }})
		if e != nil {
			t.Fatal(e)
		}
		var a, b runtime.MemStats
		var dur []int64
		runtime.GC()
		runtime.ReadMemStats(&a)
		var alloc uint64
		for rep := 0; rep < 100; rep++ {
			begin := time.Now()
			for i := 0; i < n; i++ {
				if _, e = m.create(fmt.Sprint(i)); e != nil {
					t.Fatal(e)
				}
			}
			dur = append(dur, time.Since(begin).Nanoseconds())
			if rep == 0 {
				runtime.ReadMemStats(&b)
				alloc = b.TotalAlloc - a.TotalAlloc
			}
			m.Close()
			m, e = NewServer(context.Background(), m.options)
			if e != nil {
				t.Fatal(e)
			}
		}
		sort.Slice(dur, func(i, j int) bool { return dur[i] < dur[j] })
		t.Logf("capacity N=%d allocated=%d create batch p50=%dns p95=%dns", n, alloc, dur[50], dur[95])
		m.Close()
	}
}
