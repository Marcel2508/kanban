// Package ratelimit counts recent failures per key (client IP, account, …) in a sliding
// window. It backs the login, OIDC and webhook brute-force protection.
package ratelimit

import (
	"sync"
	"time"

	"kanban/internal/clock"
)

// maxKeys bounds memory: stale keys are dropped once the map grows beyond this.
const maxKeys = 10000

// Limiter records failures per key within Window.
type Limiter struct {
	Window time.Duration

	mu    sync.Mutex
	clock clock.Clock
	hits  map[string][]time.Time
}

// New returns a limiter with the given window; c may be nil (system clock).
func New(window time.Duration, c clock.Clock) *Limiter {
	if c == nil {
		c = clock.System{}
	}
	return &Limiter{Window: window, clock: c, hits: map[string][]time.Time{}}
}

// Blocked reports whether key has at least max failures within the window.
func (l *Limiter) Blocked(key string, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := l.clock.Now().Add(-l.Window)
	keep := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(l.hits, key)
	} else {
		l.hits[key] = keep
	}
	return len(keep) >= max
}

// Fail records one failure for key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	l.hits[key] = append(l.hits[key], now)
	if len(l.hits) > maxKeys {
		cutoff := now.Add(-l.Window)
		for k, ts := range l.hits {
			if len(ts) == 0 || !ts[len(ts)-1].After(cutoff) {
				delete(l.hits, k)
			}
		}
	}
}

// KeyBytes returns the total length of the tracked keys (tests).
func (l *Limiter) KeyBytes() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for k := range l.hits {
		n += len(k)
	}
	return n
}

// Len returns the number of tracked keys (tests).
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}
