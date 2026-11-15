package translation

import "sync"

// lockedCache is a mutex-guarded map of created Vulkan objects. Lookups and
// stores take the lock separately, so creation runs outside it and
// concurrent misses may both create a value; the last one stays cached.
type lockedCache[K comparable, V any] struct {
	mutex  sync.Mutex
	values map[K]V
}

// newLockedCache returns an empty cache.
func newLockedCache[K comparable, V any]() lockedCache[K, V] {
	return lockedCache[K, V]{values: map[K]V{}}
}

// get returns the value cached under key.
func (c *lockedCache[K, V]) get(key K) (V, bool) {
	c.mutex.Lock()
	value, ok := c.values[key]
	c.mutex.Unlock()

	return value, ok
}

// put caches value under key.
func (c *lockedCache[K, V]) put(key K, value V) {
	c.mutex.Lock()
	c.values[key] = value
	c.mutex.Unlock()
}

// each calls fn for every cached value under the lock.
func (c *lockedCache[K, V]) each(fn func(V)) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	for _, value := range c.values {
		fn(value)
	}
}
