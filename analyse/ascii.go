package analyse

import (
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

const (
	identLowerCacheMaxEntries     = 8192
	identLowerCacheMaxKeyBytes    = 1 << 19
	identLowerSyncCacheMaxEntries = 131072
)

var (
	identLowerSyncCache sync.Map
	identLowerSyncCount atomic.Int32
)

type boundedStringCache struct {
	mu       sync.RWMutex
	values   map[string]string
	order    []string
	head     int
	keyBytes int
}

const identLowerCacheShardCount = 8

type shardedStringCache struct {
	shards [identLowerCacheShardCount]boundedStringCache
}

var identLowerCache = &shardedStringCache{}

func (c *boundedStringCache) load(key string) (string, bool) {
	c.mu.RLock()
	value, ok := c.values[key]
	c.mu.RUnlock()
	if !ok {
		return "", false
	}
	return value, true
}

func (c *boundedStringCache) store(key, value string) {
	if len(key) > parsedTypeCacheMaxKeySize {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, loaded := c.values[key]; loaded {
		return
	}
	if len(key) > identLowerCacheMaxKeyBytes/identLowerCacheShardCount {
		return
	}
	if c.values == nil {
		// Grow maps only with observed keys; eagerly reserving every shard's
		// maximum made the bounded cache's cold RSS unnecessarily large.
		c.values = make(map[string]string)
		c.order = make([]string, 0, identLowerCacheMaxEntries/identLowerCacheShardCount)
	}
	maxEntries := identLowerCacheMaxEntries / identLowerCacheShardCount
	maxKeyBytes := identLowerCacheMaxKeyBytes / identLowerCacheShardCount
	for len(c.order)-c.head >= maxEntries || c.keyBytes+len(key) > maxKeyBytes {
		oldest := c.order[c.head]
		c.head++
		c.keyBytes -= len(oldest)
		delete(c.values, oldest)
	}
	if c.head > 0 && c.head*2 >= len(c.order) {
		copy(c.order, c.order[c.head:])
		c.order = c.order[:len(c.order)-c.head]
		c.head = 0
	}
	c.values[key] = value
	c.order = append(c.order, key)
	c.keyBytes += len(key)
}

func (c *shardedStringCache) shard(key string) *boundedStringCache {
	// Sample a few positions instead of hashing every byte: the cache's map
	// still hashes the full key, while the shard only needs a stable spread.
	h := uint32(len(key)) * 0x9e3779b1
	if len(key) > 0 {
		h ^= uint32(key[0]) * 0x85ebca6b
		h ^= uint32(key[len(key)/2]) * 0xc2b2ae35
		h ^= uint32(key[len(key)-1]) * 0x27d4eb2f
	}
	h ^= h >> 16
	return &c.shards[h&(identLowerCacheShardCount-1)]
}

func (c *shardedStringCache) load(key string) (string, bool) {
	return c.shard(key).load(key)
}

func (c *shardedStringCache) store(key, value string) {
	c.shard(key).store(key, value)
}

// asciiLowerIdent lowercases PHP identifiers without the unicode.ToLower
// tables. Non-ASCII input falls back to strings.ToLower. Already-lowercase
// ASCII is returned unchanged and does not allocate.
func asciiLowerIdent(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return strings.ToLower(s)
		}
		if c >= 'A' && c <= 'Z' {
			if len(s) <= 128 {
				if cached, ok := identLowerSyncCache.Load(s); ok {
					return cached.(string)
				}
			}
			b := make([]byte, len(s))
			copy(b, s[:i])
			b[i] = c + ('a' - 'A')
			for j := i + 1; j < len(s); j++ {
				cj := s[j]
				if cj >= 0x80 {
					return strings.ToLower(s)
				}
				if cj >= 'A' && cj <= 'Z' {
					b[j] = cj + ('a' - 'A')
				} else {
					b[j] = cj
				}
			}
			lower := bytesAsString(b)
			if len(s) <= 128 && identLowerSyncCount.Load() < identLowerSyncCacheMaxEntries {
				if _, loaded := identLowerSyncCache.LoadOrStore(s, lower); !loaded {
					identLowerSyncCount.Add(1)
				}
			}
			return lower
		}
	}
	return s
}

func bytesAsString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}
