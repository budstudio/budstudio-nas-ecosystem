package core

import (
	"sync"
	"time"
)

// loginLimiter throttles failed logins per client IP.
type loginLimiter struct {
	mu       sync.Mutex
	hits     map[string][]time.Time
	max      int
	interval time.Duration
	now      func() time.Time
}

func newLoginLimiter(max int, interval time.Duration) *loginLimiter {
	return &loginLimiter{hits: map[string][]time.Time{}, max: max, interval: interval, now: time.Now}
}

// Allow reports whether the IP may attempt a login now.
func (l *loginLimiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.current(ip)) < l.max
}

// Fail records a failed attempt.
func (l *loginLimiter) Fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[ip] = append(l.current(ip), l.now())
}

// Reset clears the IP after a successful login.
func (l *loginLimiter) Reset(ip string) {
	l.mu.Lock()
	delete(l.hits, ip)
	l.mu.Unlock()
}

func (l *loginLimiter) current(ip string) []time.Time {
	cutoff := l.now().Add(-l.interval)
	list := l.hits[ip]
	kept := list[:0]
	for _, t := range list {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	l.hits[ip] = kept
	return kept
}

// sweep drops IPs with no recent failures.
func (l *loginLimiter) sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := l.now().Add(-l.interval)
	for ip, list := range l.hits {
		last := time.Time{}
		for _, t := range list {
			if t.After(last) {
				last = t
			}
		}
		if last.Before(cutoff) {
			delete(l.hits, ip)
		}
	}
}
