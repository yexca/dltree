package auth

import (
	"slices"
	"sync"
	"time"
)

// Throttle limits failed sign-ins per client address: after Limit failures
// within Window, further attempts are refused until the oldest failure ages
// out.
type Throttle struct {
	Limit  int
	Window time.Duration

	mu       sync.Mutex
	now      func() time.Time
	failures map[string][]time.Time
}

// maxTrackedAddrs bounds the throttle's memory; past it, expired entries are
// pruned and, if still full, the oldest tracked addresses are evicted.
const maxTrackedAddrs = 10000

// NewThrottle returns the sign-in throttle: 5 failures a minute.
func NewThrottle() *Throttle {
	return &Throttle{Limit: 5, Window: time.Minute, now: time.Now, failures: map[string][]time.Time{}}
}

// SetClock replaces the clock; tests use it.
func (t *Throttle) SetClock(now func() time.Time) {
	t.mu.Lock()
	t.now = now
	t.mu.Unlock()
}

// Allow reports whether addr may try to sign in. When it may not, retryAfter
// is how long until it may.
func (t *Throttle) Allow(addr string) (ok bool, retryAfter time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.allowLocked(addr, t.now())
}

// Attempt checks the throttle for addr, runs check while holding the lock,
// and records a failure or resets on success atomically so concurrent sign-in
// requests from the same address cannot bypass the limit.
func (t *Throttle) Attempt(addr string, check func() bool) (allowed, passed bool, retryAfter time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if ok, retry := t.allowLocked(addr, now); !ok {
		return false, false, retry
	}
	if check() {
		delete(t.failures, addr)
		return true, true, 0
	}
	t.recordFailureLocked(addr, now)
	return true, false, 0
}

// Fail records a failed attempt from addr.
func (t *Throttle) Fail(addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.recordFailureLocked(addr, t.now())
}

// Reset forgets addr's failures after a successful sign-in.
func (t *Throttle) Reset(addr string) {
	t.mu.Lock()
	delete(t.failures, addr)
	t.mu.Unlock()
}

func (t *Throttle) allowLocked(addr string, now time.Time) (bool, time.Duration) {
	recent := t.recent(addr, now)
	if len(recent) < t.Limit {
		return true, 0
	}
	return false, recent[len(recent)-t.Limit].Add(t.Window).Sub(now)
}

func (t *Throttle) recordFailureLocked(addr string, now time.Time) {
	if _, exists := t.failures[addr]; !exists && len(t.failures) >= maxTrackedAddrs {
		for a := range t.failures {
			t.recent(a, now)
		}
		if len(t.failures) >= maxTrackedAddrs {
			type entry struct {
				addr string
				last time.Time
			}
			all := make([]entry, 0, len(t.failures))
			for a, list := range t.failures {
				all = append(all, entry{addr: a, last: list[len(list)-1]})
			}
			slices.SortFunc(all, func(a, b entry) int { return a.last.Compare(b.last) })
			evict := len(all) - maxTrackedAddrs*3/4
			for i := 0; i < evict && i < len(all); i++ {
				delete(t.failures, all[i].addr)
			}
		}
	}
	t.failures[addr] = append(t.recent(addr, now), now)
}

// recent drops failures older than the window and returns the rest.
func (t *Throttle) recent(addr string, now time.Time) []time.Time {
	list := t.failures[addr]
	i := 0
	for i < len(list) && now.Sub(list[i]) >= t.Window {
		i++
	}
	list = list[i:]
	if len(list) == 0 {
		delete(t.failures, addr)
		return nil
	}
	t.failures[addr] = list
	return list
}
