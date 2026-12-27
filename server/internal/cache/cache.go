// Package cache holds small in-process caches for data that rarely changes.
package cache

import (
	"sync"
	"time"
)

// ttl bounds how long an edit made outside this process (e.g. by hand in
// psql) can go unnoticed. Edits made through ServerHub call Invalidate.
const ttl = 5 * time.Minute

// Value caches one loaded value. The zero value is ready to use. Callers
// share the returned value, so they must not modify it.
type Value[T any] struct {
	mu      sync.Mutex
	val     T
	expires time.Time
}

// Get returns the cached value, calling load when it is missing or expired.
// A failed load is not cached.
//
// The lock is held while loading so that an Invalidate that follows a write
// cannot be overtaken by a load that read the old rows.
func (c *Value[T]) Get(load func() (T, error)) (T, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.expires) {
		return c.val, nil
	}
	v, err := load()
	if err != nil {
		var zero T
		return zero, err
	}
	c.val, c.expires = v, time.Now().Add(ttl)
	return v, nil
}

// Invalidate drops the cached value. Call it after the write has committed.
func (c *Value[T]) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expires = time.Time{}
}
