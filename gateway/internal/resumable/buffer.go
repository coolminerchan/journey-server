// Package resumable keeps a bounded, acknowledged byte stream across HTTPS
// transport interruptions. Game requests are never replayed into the game twice.
package resumable

import (
	"context"
	"errors"
	"sync"
)

const chunkSize = 32 << 10
const defaultBuffer = 4 << 20

var errOffset = errors.New("invalid stream position")
var errClosed = errors.New("stream closed")

type segment struct {
	offset uint64
	data   []byte
}
type sendBuffer struct {
	mu        sync.Mutex
	base, end uint64
	segments  []segment
	limit     int
	closed    bool
	changed   chan struct{}
}

func newBuffer(limit int) *sendBuffer {
	if limit <= 0 {
		limit = defaultBuffer
	}
	return &sendBuffer{limit: limit, changed: make(chan struct{})}
}

func (b *sendBuffer) notify() { close(b.changed); b.changed = make(chan struct{}) }

func (b *sendBuffer) append(ctx context.Context, data []byte) error {
	for len(data) > 0 {
		n := min(len(data), chunkSize, b.limit)
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			return errClosed
		}
		if b.end-b.base+uint64(n) <= uint64(b.limit) {
			copyData := append([]byte(nil), data[:n]...)
			b.segments = append(b.segments, segment{b.end, copyData})
			b.end += uint64(n)
			b.notify()
			b.mu.Unlock()
			data = data[n:]
			continue
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
	return nil
}

func (b *sendBuffer) ack(position uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if position < b.base || position > b.end {
		return errOffset
	}
	if position == b.base {
		return nil
	}
	b.base = position
	i := 0
	for i < len(b.segments) && b.segments[i].offset+uint64(len(b.segments[i].data)) <= position {
		b.segments[i] = segment{}
		i++
	}
	b.segments = b.segments[i:]
	if len(b.segments) > 0 && b.segments[0].offset < position {
		first := &b.segments[0]
		first.data = first.data[position-first.offset:]
		first.offset = position
	}
	b.notify()
	return nil
}

func (b *sendBuffer) next(ctx context.Context, position uint64) (segment, error) {
	for {
		b.mu.Lock()
		if position < b.base || position > b.end {
			b.mu.Unlock()
			return segment{}, errOffset
		}
		for _, s := range b.segments {
			if position >= s.offset && position < s.offset+uint64(len(s.data)) {
				result := segment{position, append([]byte(nil), s.data[position-s.offset:]...)}
				b.mu.Unlock()
				return result, nil
			}
		}
		if b.closed {
			b.mu.Unlock()
			return segment{}, errClosed
		}
		changed := b.changed
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return segment{}, ctx.Err()
		case <-changed:
		}
	}
}

func (b *sendBuffer) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.closed = true
		b.notify()
	}
}
