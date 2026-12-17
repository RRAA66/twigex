// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	footerCacheSize = 256
	// footerCacheAge bounds how long a footer is kept. A write on this server
	// drops it at once; the age covers a write that is not announced here,
	// such as one made by another server.
	footerCacheAge = 30 * time.Second
)

// footerCache keeps grid footers, so that opening a grid again or another
// tab asking for the same footer does not total every row again. A footer is
// kept under what it was worked out from: the viewer's rows, hidden fields
// and filter, the table's fields, and how many writes the table and the
// tables its rollups read have had.
type footerCache struct {
	mu      sync.Mutex
	writes  map[string]uint64
	entries map[string]*keptFooter
}

type keptFooter struct {
	done   chan struct{}
	totals map[string]any
	failed bool
	made   time.Time
}

// tableWritten forgets the footers that read the tables.
func (c *footerCache) tableWritten(tableIDs ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.writes == nil {
		c.writes = map[string]uint64{}
	}

	for _, id := range tableIDs {
		if id != "" {
			c.writes[id]++
		}
	}
}

// key names a footer by what it is worked out from. The write counts are read
// before the rows are, so a write that lands while it is worked out leaves it
// under counts no later request asks for.
func (c *footerCache) key(tableIDs []string, viewer any) (string, error) {
	c.mu.Lock()
	writes := make([]string, len(tableIDs))
	for i, id := range tableIDs {
		writes[i] = id + ":" + strconv.FormatUint(c.writes[id], 10)
	}
	c.mu.Unlock()

	text, err := json.Marshal([]any{writes, viewer})
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256(text)

	return hex.EncodeToString(sum[:]), nil
}

// get gives the footer kept under key, or works it out with work and keeps
// it. Requests for a footer being worked out wait for it, until their ctx
// ends; if it fails, each works it out on its own.
func (c *footerCache) get(ctx context.Context, key string, work func() (map[string]any, error)) (map[string]any, error) {
	c.mu.Lock()
	kept, ok := c.entries[key]
	if ok && time.Since(kept.made) < footerCacheAge {
		c.mu.Unlock()

		select {
		case <-kept.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		if kept.failed {
			return work()
		}

		return maps.Clone(kept.totals), nil
	}

	kept = &keptFooter{done: make(chan struct{}), made: time.Now(), failed: true}
	c.keep(key, kept)
	c.mu.Unlock()

	defer c.settle(key, kept)

	totals, err := work()
	kept.totals, kept.failed = totals, err != nil

	return maps.Clone(totals), err
}

// settle lets the requests waiting for kept go, and drops it unless it was
// worked out, so that one whose work failed or panicked is not kept.
func (c *footerCache) settle(key string, kept *keptFooter) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if kept.failed && c.entries[key] == kept {
		delete(c.entries, key)
	}

	close(kept.done)
}

// keep adds a footer, first dropping the old ones when it is full. It is
// called with mu held.
func (c *footerCache) keep(key string, kept *keptFooter) {
	if c.entries == nil {
		c.entries = map[string]*keptFooter{}
	}

	if len(c.entries) >= footerCacheSize {
		maps.DeleteFunc(c.entries, func(_ string, e *keptFooter) bool { return time.Since(e.made) >= footerCacheAge })
	}

	if len(c.entries) >= footerCacheSize {
		oldest := slices.MinFunc(slices.Collect(maps.Keys(c.entries)), func(x, y string) int {
			return c.entries[x].made.Compare(c.entries[y].made)
		})
		delete(c.entries, oldest)
	}

	c.entries[key] = kept
}
