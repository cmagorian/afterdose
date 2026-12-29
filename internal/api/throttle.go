package api

import (
	"sync"
	"time"
)

const (
	// maxTries is how many sign-ins one email gets inside a window before one succeeds.
	maxTries  = 10
	tryWindow = 15 * time.Minute

	// maxHashes is how many passwords are checked at once. Each one takes real processor time.
	maxHashes = 4
)

// tries counts sign-ins for one email since a time.
type tries struct {
	count int
	since time.Time
}

// throttle slows password guessing. It lives in memory, so a restart clears it.
type throttle struct {
	mu      sync.Mutex
	seen    map[string]tries
	hashing chan struct{}
}

func newThrottle() throttle {
	return throttle{seen: map[string]tries{}, hashing: make(chan struct{}, maxHashes)}
}

// allow counts a try for key and reports whether it may go on. It counts before
// the password is checked, so tries sent together cannot slip past.
func (t *throttle) allow(key string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, seen := range t.seen {
		if now.Sub(seen.since) >= tryWindow {
			delete(t.seen, k)
		}
	}
	try, ok := t.seen[key]
	if !ok {
		try.since = now
	}
	try.count++
	t.seen[key] = try
	return try.count <= maxTries
}

// clear forgets key's tries.
func (t *throttle) clear(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.seen, key)
}

// hash waits for a turn to check a password and returns the function that ends it.
func (t *throttle) hash() func() {
	t.hashing <- struct{}{}
	return func() { <-t.hashing }
}
