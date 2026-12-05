package api

import (
	"sync"
	"time"
)

// finishedOnce remembers which titles each viewer has just finished, so the
// work that follows from finishing one (history, watchlist, Home) is done at
// the first progress report past the line and not at every report after it.
type finishedOnce struct {
	mu sync.Mutex
	m  map[[2]int64]time.Time
}

// finishedAgain is how long a finished title stays remembered. A rewatch
// after that counts as finishing it again.
const finishedAgain = 30 * time.Minute

// first reports whether this is the first time in a while that the viewer
// finished the item, and remembers it.
func (f *finishedOnce) first(uid, item int64) bool {
	now := time.Now()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil {
		f.m = map[[2]int64]time.Time{}
	}
	k := [2]int64{uid, item}
	if t, ok := f.m[k]; ok && now.Sub(t) < finishedAgain {
		f.m[k] = now // still in the credits
		return false
	}
	if len(f.m) > 1000 {
		for o, t := range f.m {
			if now.Sub(t) >= finishedAgain {
				delete(f.m, o)
			}
		}
	}
	f.m[k] = now
	return true
}

// clear forgets the item for the viewer: it is being watched again from
// before the end (rewound, or started over).
func (f *finishedOnce) clear(uid, item int64) {
	f.mu.Lock()
	delete(f.m, [2]int64{uid, item})
	f.mu.Unlock()
}
