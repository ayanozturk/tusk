package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ayanozturk/tusk/analyse"
	"github.com/ayanozturk/tusk/ast"
	"github.com/ayanozturk/tusk/syntax"
)

// Bump the namespace when binding semantics or the record format changes.
func cacheDirectory(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("-cache requires -root")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(base, "tusk-mcp", "v0.5.0", fmt.Sprintf("%x", sha256.Sum256([]byte(root))))
	return path, os.MkdirAll(path, 0700)
}

type bindingRecord struct {
	Uses  []analyse.NameUse
	Sites []callSite
}

func (p *project) cachePath(path string) string {
	return filepath.Join(p.cacheDir, fmt.Sprintf("%x.bin", sha256.Sum256([]byte(path))))
}

// Cover the input identity and payload with one checksum. A missing, stale
// or truncated entry is a cache miss. Only read from the user's private cache.
func recordDigest(path string, sum [32]byte, data []byte) []byte {
	h := sha256.New()
	h.Write([]byte(path))
	h.Write(sum[:])
	h.Write(data)
	return h.Sum(nil)
}

const maxRecord = 8 << 20

func (p *project) loadRecord(path string, sum [32]byte) (bindingRecord, bool) {
	var r bindingRecord
	if p.cacheDir == "" {
		return r, false
	}
	f, err := os.Open(p.cachePath(path))
	if err != nil {
		return r, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxRecord+1))
	if err != nil || len(b) < 32 || len(b) > maxRecord || !bytes.Equal(b[:32], recordDigest(path, sum, b[32:])) {
		return r, false
	}
	err = gob.NewDecoder(bytes.NewReader(b[32:])).Decode(&r)
	return r, err == nil
}

func (p *project) storeRecord(path string, sum [32]byte, r bindingRecord) {
	if p.cacheDir == "" {
		return
	}
	var b bytes.Buffer
	if gob.NewEncoder(&b).Encode(r) != nil || b.Len()+32 > maxRecord {
		return
	}
	f, err := os.CreateTemp(p.cacheDir, ".binding-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(recordDigest(path, sum, b.Bytes()))
	if err == nil {
		_, err = f.Write(b.Bytes())
	}
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), p.cachePath(path))
	}
}

// Keep a separate baseline because navigation may refresh several times
// between semantic queries. Stage changes before replacing the resolver.
func (p *project) semanticIndex(ctx context.Context, s snapshot) (*analyse.ProjectIndex, error) {
	if p.resolver != nil && !p.dirty {
		return p.resolver, nil
	}
	parsed := make(map[string][]ast.Node, len(s.paths))
	var changed []string
	for _, path := range s.paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if old, ok := p.indexHashes[path]; ok && old == p.hashes[path] {
			parsed[path] = p.parsed[path]
			continue
		}
		parsed[path], _ = syntax.ParseASTForIndex(s.files[path])
		changed = append(changed, path)
	}
	for path := range p.indexHashes {
		if _, ok := parsed[path]; !ok {
			changed = append(changed, path)
		}
	}
	idx, changes := analyse.BuildProjectIndexIncrementalWithChanges(p.resolver, parsed, changed)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.invalidateDiagnostics(changed, changes, idx)
	p.parsed, p.indexHashes, p.resolver, p.dirty = parsed, p.hashes, idx, false
	return idx, nil
}
