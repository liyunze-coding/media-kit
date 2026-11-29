package main

import (
	"sync"
	"time"
)

type cacheEntry struct {
	expiresAt time.Time
	value     any
}

type Cache struct {
	mu    sync.RWMutex
	store map[string]cacheEntry
}

func NewCache() *Cache {
	return &Cache{
		store: make(map[string]cacheEntry),
	}
}

func (c *Cache) Get(key string) (any, bool) {
	c.mu.RLock()
	entry, ok := c.store[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}

	if !time.Now().Before(entry.expiresAt) {
		c.mu.Lock()
		if current, exists := c.store[key]; exists && !time.Now().Before(current.expiresAt) {
			delete(c.store, key)
		}
		c.mu.Unlock()
		return nil, false
	}

	return entry.value, true
}

func (c *Cache) Set(key string, value any, ttl time.Duration) {
	c.mu.Lock()
	c.store[key] = cacheEntry{
		expiresAt: time.Now().Add(ttl),
		value:     value,
	}
	c.mu.Unlock()
}

func (c *Cache) Invalidate(key string) {
	c.mu.Lock()
	delete(c.store, key)
	c.mu.Unlock()
}
