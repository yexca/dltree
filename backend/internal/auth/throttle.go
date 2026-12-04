package auth

import (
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

// maxTrackedAddrs bounds the throttle's memory; past it, addresses with no
// recent failure are dropped.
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
	now := t.now()
	recent := t.recent(addr, now)
	if len(recent) < t.Limit {
		return true, 0
	}
	return false, recent[len(recent)-t.Limit].Add(t.Window).Sub(now)
}

// Fail records a failed attempt from addr.
func (t *Throttle) Fail(addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if len(t.failures) >= maxTrackedAddrs {
		for a := range t.failures {
			if len(t.recent(a, now)) == 0 {
				delete(t.failures, a)
			}
		}
	}
	t.failures[addr] = append(t.recent(addr, now), now)
}

// Reset forgets addr's failures after a successful sign-in.
func (t *Throttle) Reset(addr string) {
	t.mu.Lock()
	delete(t.failures, addr)
	t.mu.Unlock()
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
