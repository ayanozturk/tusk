package sharedcache

import (
	"bytes"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"weak"
)

var fileContentCache sync.Map
var linesCache sync.Map
var linesCacheCount atomic.Int64

// linesCacheEvictionThreshold bounds the split-lines cache's live entry
// count as a memory safety valve for very long-lived processes, not as a
// per-corpus budget: linesCacheCount tracks the actual number of live
// entries (incremented on store, decremented on individual eviction), so a
// single full pass over a corpus at or above this size no longer triggers
// a full-cache clear mid-analysis. It previously counted cumulative
// stores-since-last-clear rather than live entries and was set to 10,000,
// which is smaller than several real-world corpora this project already
// benchmarks against (e.g. test_projects/drupal has 10,856 files),
// causing the cache to thrash: clear itself before a single warm-loop
// iteration even finished, forcing every remaining file to re-split.
// Mutable so tests can exercise eviction without inserting hundreds of
// thousands of entries.
var linesCacheEvictionThreshold int64 = 200000

// GetCachedFileContent loads file content from cache or disk, and stores it in cache if not present.
func GetCachedFileContent(filename string) ([]byte, error) {
	if val, ok := fileContentCache.Load(filename); ok {
		return val.([]byte), nil
	}
	content, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	fileContentCache.Store(filename, content)
	return content, nil
}

// StoreCachedFileContent stores already-read file content for later reuse.
func StoreCachedFileContent(filename string, content []byte) {
	fileContentCache.Store(filename, content)
}

// DeleteCachedFileContent removes a file's content from the cache to free memory.
func DeleteCachedFileContent(filename string) {
	fileContentCache.Delete(filename)
}

type linesCacheEntry struct {
	length    int
	firstByte byte
	lastByte  byte
	lines     []string
	cleanup   runtime.Cleanup
}

func decrementLinesCacheCount() {
	// Saturating decrement: concurrent ClearLinesCache may already have
	// zeroed the counter before this delete lands.
	for {
		c := linesCacheCount.Load()
		if c <= 0 {
			return
		}
		if linesCacheCount.CompareAndSwap(c, c-1) {
			return
		}
	}
}

func cleanupLinesCacheEntry(key weak.Pointer[byte]) {
	if _, ok := linesCache.LoadAndDelete(key); ok {
		decrementLinesCacheCount()
	}
}

// SplitLinesCached converts content into lines once per backing array.
// Cache keys use weak pointers with automatic GC cleanup so unreachable
// source backing arrays can be reclaimed without manual deletion; callers
// may still call DeleteCachedLines for immediate deterministic release.
func SplitLinesCached(content []byte) []string {
	if len(content) == 0 {
		return nil
	}
	ptr := &content[0]
	key := weak.Make(ptr)
	first := content[0]
	last := content[len(content)-1]

	var existingCleanup runtime.Cleanup
	var hasExisting bool
	if v, ok := linesCache.Load(key); ok {
		entry := v.(linesCacheEntry)
		if entry.length == len(content) && entry.firstByte == first && entry.lastByte == last {
			return entry.lines
		}
		// A different view or edge mutation of this backing array replaces
		// its entry without double-counting linesCacheCount.
		existingCleanup = entry.cleanup
		hasExisting = true
	} else if linesCacheCount.Add(1) > linesCacheEvictionThreshold {
		// ClearLinesCache zeros the live counter. Re-count the entry we are
		// about to store so eviction does not leave the cache under-counted
		// (which would delay the next safety-valve clear).
		ClearLinesCache()
		linesCacheCount.Add(1)
	}

	src := string(content)
	lines := make([]string, 0, bytes.Count(content, []byte{'\n'})+1)
	start := 0
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			end := i
			if end > start && src[end-1] == '\r' {
				end--
			}
			lines = append(lines, src[start:end])
			start = i + 1
		}
	}
	end := len(src)
	if end > start && src[end-1] == '\r' {
		end--
	}
	lines = append(lines, src[start:end])

	cleanup := existingCleanup
	if !hasExisting {
		cleanup = runtime.AddCleanup(ptr, cleanupLinesCacheEntry, key)
	}
	prev, loaded := linesCache.Swap(key, linesCacheEntry{
		length:    len(content),
		firstByte: first,
		lastByte:  last,
		lines:     lines,
		cleanup:   cleanup,
	})
	if loaded && !hasExisting {
		prev.(linesCacheEntry).cleanup.Stop()
		decrementLinesCacheCount()
	}
	return lines
}

// DeleteCachedLines removes cached split lines for content.
func DeleteCachedLines(content []byte) {
	if len(content) == 0 {
		return
	}
	key := weak.Make(&content[0])
	if v, ok := linesCache.LoadAndDelete(key); ok {
		v.(linesCacheEntry).cleanup.Stop()
		decrementLinesCacheCount()
	}
}

// ClearLinesCache removes all cached split-line entries.
func ClearLinesCache() {
	linesCacheCount.Store(0)
	linesCache.Range(func(k, _ any) bool {
		if v, ok := linesCache.LoadAndDelete(k); ok {
			v.(linesCacheEntry).cleanup.Stop()
		}
		return true
	})
}
