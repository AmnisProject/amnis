// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package ulm

import (
	"log/slog"
	"math"
	"strings"
	"sync"
)

// Domain matching priority tiers.
const (
	PriorityNormal uint8 = 0
	PriorityCustom uint8 = 1
)

// node represents a reversed-label trie node.
// children is allocated lazily (nil for leaves) to cut heap usage by 5-10x on 128 MB MIPS routers.
// priority + isLeaf + sourceIdx fit cleanly into 4 bytes with zero extra padding on MIPS32.
type node struct {
	routeID   RouteID
	isLeaf    bool
	priority  uint8
	sourceIdx uint16
	children  map[string]*node
}

type radixEngine struct {
	root      *node
	logger    *slog.Logger
	mu        sync.RWMutex
	sources   []string
	sourceMap map[string]uint16
}

// NewRadixEngine creates a memory-efficient reversed-label domain matching engine.
func NewRadixEngine(logger *slog.Logger) Engine {
	if logger == nil {
		logger = slog.Default()
	}
	return &radixEngine{
		root:      &node{},
		logger:    logger.With(slog.String("component", "ulm")),
		sourceMap: make(map[string]uint16, 16),
	}
}

func (e *radixEngine) internSourceLocked(source string) uint16 {
	source = strings.TrimSpace(source)
	if source == "" {
		return 0
	}
	if idx, ok := e.sourceMap[source]; ok {
		return idx
	}
	if len(e.sources) >= math.MaxUint16-1 {
		return 0
	}
	e.sources = append(e.sources, source)
	n := len(e.sources)
	if n < 0 || n > math.MaxUint16 {
		return 0
	}
	idx := uint16(n)
	e.sourceMap[source] = idx
	return idx
}

func (e *radixEngine) lookupSourceLocked(idx uint16) string {
	if idx == 0 || int(idx) > len(e.sources) {
		return ""
	}
	return e.sources[idx-1]
}

// Add inserts a domain into the index in reversed label order (TLD -> host).
func (e *radixEngine) Add(domain string, id RouteID) {
	e.AddWithSource(domain, id, "")
}

// AddWithSource inserts a domain at normal priority with its originating list label.
func (e *radixEngine) AddWithSource(domain string, id RouteID, source string) {
	e.AddWithPriority(domain, id, source, PriorityNormal)
}

// AddWithPriority inserts a domain with explicit priority (PriorityCustom overrides PriorityNormal).
func (e *radixEngine) AddWithPriority(domain string, id RouteID, source string, prio uint8) {
	e.mu.Lock()
	defer e.mu.Unlock()

	domain = strings.TrimSpace(strings.ToLower(domain))
	if domain == "" || strings.HasPrefix(domain, ".") || strings.Contains(domain, "..") {
		e.logger.Debug("attempted to add invalid domain", slog.Uint64("count", uint64(id)))
		return
	}

	// Defense-in-depth: refuse bare single-label TLDs (e.g. "com", ".ru") so Radix Tree can never match an entire TLD.
	if !strings.Contains(domain, ".") {
		return
	}

	curr := e.root
	end := len(domain)
	segCount := 0
	for i := len(domain) - 1; i >= -1; i-- {
		if i == -1 || domain[i] == '.' {
			seg := domain[i+1 : end]
			if seg != "" {
				if curr.children == nil {
					curr.children = make(map[string]*node, 1)
				}
				next, ok := curr.children[seg]
				if !ok {
					next = &node{}
					curr.children[seg] = next
				}
				curr = next
				segCount++
			}
			end = i
		}
	}
	if segCount >= 2 {
		if curr.isLeaf {
			if curr.priority > prio {
				return
			}
			// RouteBypass (0) always takes precedence over unlock routes at equal priority.
			if curr.priority == prio && curr.routeID == RouteBypass && id != RouteBypass {
				return
			}
		}
		curr.routeID = id
		curr.isLeaf = true
		curr.priority = prio
		if srcIdx := e.internSourceLocked(source); srcIdx > 0 {
			curr.sourceIdx = srcIdx
		}
	}
}

// Match returns the most specific RouteID matching domain (longest suffix match).
// Zero heap allocations during label traversal.
func (e *radixEngine) Match(domain string) (RouteID, bool) {
	id, _, ok := e.MatchWithSource(domain)
	return id, ok
}

// MatchWithSource returns the matching RouteID and originating list name (longest suffix match).
func (e *radixEngine) MatchWithSource(domain string) (RouteID, string, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if domain == "" {
		return RouteBypass, "", false
	}

	domain = strings.ToLower(strings.TrimSuffix(domain, "."))

	curr := e.root
	var lastFoundID RouteID
	var lastSourceIdx uint16
	var lastPrio uint8
	var found bool

	end := len(domain)
	for i := len(domain) - 1; i >= -1; i-- {
		if i == -1 || domain[i] == '.' {
			seg := domain[i+1 : end]
			if seg != "" {
				if curr.children == nil {
					break
				}
				next, ok := curr.children[seg]
				if !ok {
					break
				}
				curr = next
				if curr.isLeaf && shouldOverrideMatch(found, lastPrio, lastFoundID, curr.priority, curr.routeID) {
					lastFoundID = curr.routeID
					lastSourceIdx = curr.sourceIdx
					lastPrio = curr.priority
					found = true
				}
			}
			end = i
		}
	}

	if !found {
		return RouteBypass, "", false
	}
	return lastFoundID, e.lookupSourceLocked(lastSourceIdx), true
}

func shouldOverrideMatch(found bool, prevPrio uint8, prevID RouteID, nextPrio uint8, nextID RouteID) bool {
	if !found || nextPrio > prevPrio {
		return true
	}
	if nextPrio < prevPrio {
		return false
	}
	// At normal priority, an ancestor bypass protects all subdomains from normal unlock lists.
	// Explicit PriorityCustom rules always allow narrower subdomain overrides.
	if nextPrio == PriorityNormal && prevID == RouteBypass && nextID != RouteBypass {
		return false
	}
	return true
}

// Clear resets the trie index.
func (e *radixEngine) Clear() {
	e.mu.Lock()
	defer e.mu.Unlock()

	count := len(e.root.children)
	e.root = &node{}
	e.sources = nil
	e.sourceMap = make(map[string]uint16, 16)
	e.logger.Info("domain index cleared", slog.Int("bytes", count))
}
