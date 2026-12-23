package main

import (
	"sync"
	"time"
)

// rateLimit allows each key a number of requests per minute (one installation's batches): a
// client with a bug cannot fill the database. A fixed window is enough here, and so is each
// replica counting for itself.
type rateLimit struct {
	mu     sync.Mutex
	perMin int
	window time.Time
	seen   map[int64]int
}

func newRateLimit(perMin int) *rateLimit { return &rateLimit{perMin: perMin, seen: map[int64]int{}} }

func (l *rateLimit) allow(key int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := now.Truncate(time.Minute); !w.Equal(l.window) {
		l.window, l.seen = w, map[int64]int{}
	}
	l.seen[key]++
	return l.seen[key] <= l.perMin
}
