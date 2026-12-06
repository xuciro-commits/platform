package kernel

import (
	"maps"
	"math/bits"
	"sync"
	"sync/atomic"
	"time"
)

const changeWakeShards = 64

type changeSnapshot struct {
	seq    int64
	data   int64
	global int64
	meta   int64
	owners map[string]int64
	ops    map[string]int64
	wakes  *[changeWakeShards]chan struct{}
	active atomic.Uint64
}

func newWakeShards() *[changeWakeShards]chan struct{} {
	var w [changeWakeShards]chan struct{}
	for i := range w {
		w[i] = make(chan struct{})
	}
	return &w
}

type ChangeFeed struct {
	mu          sync.Mutex
	seq         int64
	data        int64
	global      int64
	owners      map[string]int64
	opsOwners   map[string]int64
	pendingData map[string]bool
	wakes       *[changeWakeShards]chan struct{}
	snap        atomic.Pointer[changeSnapshot]
	rr          atomic.Uint64
}

func (c *ChangeFeed) Mark(data bool, owner string, deferred func() bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if data && deferred() {
		if c.pendingData == nil {
			c.pendingData = map[string]bool{}
		}
		c.pendingData[owner] = true
		return false
	}
	c.seq++
	switch {
	case !data:
		if c.opsOwners == nil {
			c.opsOwners = map[string]int64{}
		}
		c.opsOwners[owner]++
	case owner == "":
		c.data++
		c.global++
	default:
		c.data++
		c.bump(owner)
	}
	c.release()
	return true
}

func (c *ChangeFeed) Flush() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	pending := len(c.pendingData) > 0
	for owner := range c.pendingData {
		c.seq++
		c.data++
		if owner == "" {
			c.global++
		} else {
			c.bump(owner)
		}
	}
	c.pendingData = nil
	if pending {
		c.release()
	} else if s := c.snap.Load(); s == nil || s.seq != c.seq {
		c.publishLocked()
	}
	return pending
}

func (c *ChangeFeed) bump(owner string) {
	if c.owners == nil {
		c.owners = map[string]int64{}
	}
	c.owners[owner]++
}

func (c *ChangeFeed) release() {
	prev := c.snap.Load()
	old := c.wakes
	c.wakes = newWakeShards()
	c.publishLocked()
	if old == nil {
		return
	}
	var mask uint64
	if prev != nil && prev.wakes == old {
		mask = prev.active.Load()
	}
	if bits.OnesCount64(mask) <= 2 {
		for i := range old {
			close(old[i])
		}
		return
	}
	close(old[0])
	go func(w *[changeWakeShards]chan struct{}) {
		time.Sleep(4 * time.Millisecond)
		for i := 1; i < changeWakeShards; i += 2 {
			end := min(i+2, changeWakeShards)
			for j := i; j < end; j++ {
				close(w[j])
			}
			if end < changeWakeShards {
				time.Sleep(1200 * time.Microsecond)
			}
		}
	}(old)
}

func (c *ChangeFeed) publishLocked() {
	if c.wakes == nil {
		c.wakes = newWakeShards()
	}
	c.snap.Store(&changeSnapshot{
		seq:    c.seq,
		data:   c.data,
		global: c.global,
		meta:   c.owners["platform"] + c.owners["enterprise"] + c.owners["build"],
		owners: maps.Clone(c.owners),
		ops:    maps.Clone(c.opsOwners),
		wakes:  c.wakes,
	})
}

func (c *ChangeFeed) current() *changeSnapshot {
	if s := c.snap.Load(); s != nil {
		return s
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.snap.Load(); s != nil {
		return s
	}
	c.publishLocked()
	return c.snap.Load()
}

func (c *ChangeFeed) State() (int64, int64, <-chan struct{}) {
	s := c.current()
	idx := (c.rr.Add(1) - 1) & (changeWakeShards - 1)
	s.active.Or(uint64(1) << idx)
	return s.seq, s.data, s.wakes[idx]
}

func (c *ChangeFeed) Operations() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq + int64(len(c.pendingData))
}

func (c *ChangeFeed) Versions() (global, meta, seq int64, owners, ops map[string]int64) {
	s := c.current()
	return s.global, s.meta, s.seq, s.owners, s.ops
}
