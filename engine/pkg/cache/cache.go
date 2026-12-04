package cache

import (
	"sync"
	"time"
)

var (
	cacheTime = 3 * time.Minute // 十分钟
)

type (
	Key                 comparable
	Cache[K Key, V any] struct {
		dict     sync.Map
		accessMu sync.Mutex

		// 缓存时间
		cacheTime time.Duration
	}

	valueInterface struct {
		v          any
		activeTime time.Time
	}
)

func newValueInterface(v any) *valueInterface {
	return &valueInterface{
		v:          v,
		activeTime: time.Now(),
	}
}

func New[K Key, V any](cacheTime time.Duration) *Cache[K, V] {
	c := &Cache[K, V]{
		dict:      sync.Map{},
		cacheTime: cacheTime,
	}
	if cacheTime > 0 {
		go c.check()
	}

	return c
}

func (c *Cache[K, V]) check() {
	ticker := time.NewTicker(time.Minute * 15)
	for now := range ticker.C {
		c.expire(now)
	}
}

// Serialize expiry with refreshes. Set may replace a scanned entry concurrently.
func (c *Cache[K, V]) expire(now time.Time) {
	c.dict.Range(func(k, v any) bool {
		entry := v.(*valueInterface)
		c.accessMu.Lock()
		if entry.activeTime.Add(c.cacheTime).Before(now) {
			c.dict.CompareAndDelete(k, entry)
		}
		c.accessMu.Unlock()
		return true
	})
}

/*
通过k获取缓存的v
*/
func (c *Cache[K, V]) Get(k K) (V, bool) {
	if c.cacheTime > 0 {
		c.accessMu.Lock()
		defer c.accessMu.Unlock()
	}
	ojb, ok := c.dict.Load(k)
	if !ok {
		var v V
		return v, false
	}
	if c.cacheTime > 0 {
		ojb.(*valueInterface).activeTime = time.Now()
	}

	return ojb.(*valueInterface).v.(V), ok
}

func (c *Cache[K, V]) Set(k K, v V) bool {
	ojb := newValueInterface(v)
	c.dict.Store(k, ojb)
	return true
}

func (c *Cache[K, V]) Del(k K) {
	c.dict.Delete(k)
}

func (c *Cache[K, V]) Range(f func(key K, value V) bool) {
	c.dict.Range(func(k, v any) bool {
		return f(k.(K), v.(*valueInterface).v.(V))
	})
}
