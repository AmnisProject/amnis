// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"bufio"
	"bytes"
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultIPSetRefreshTTL = 5 * time.Second
	defaultIPSetTimeout    = 2 * time.Second
)

// IPSetProvider publishes IPSetCount into IntelSnapshot with TTL caching.
// Supports both Keenetic ipset sets and OpenWrt nftables sets.
type IPSetProvider struct {
	exec     ExecRunner
	nftTable string
	setName  string
	ttl      time.Duration
	timeout  time.Duration

	mu         sync.RWMutex
	count      int
	lastUpdate time.Time
}

// NewIPSetProvider constructs a provider that queries the given kernel IPSet name.
func NewIPSetProvider(runner ExecRunner, setName string) *IPSetProvider {
	return &IPSetProvider{
		exec:    runner,
		setName: setName,
		ttl:     defaultIPSetRefreshTTL,
		timeout: defaultIPSetTimeout,
	}
}

// NewNFTSetProvider constructs a provider that counts entries in an nftables inet set.
func NewNFTSetProvider(runner ExecRunner, table, setName string) *IPSetProvider {
	if table == "" {
		table = "amnis"
	}
	return &IPSetProvider{
		exec:     runner,
		nftTable: table,
		setName:  setName,
		ttl:      defaultIPSetRefreshTTL,
		timeout:  defaultIPSetTimeout,
	}
}

// ID returns the telemetry identifier for this provider.
func (p *IPSetProvider) ID() string { return "ipset" }

// Provide fills IntelSnapshot.IPSetCount from cache, refreshing when stale.
func (p *IPSetProvider) Provide(ctx context.Context, s *Snapshot) {
	p.mu.RLock()
	stale := time.Since(p.lastUpdate) >= p.ttl
	count := p.count
	p.mu.RUnlock()

	if stale {
		if freshCount, ok := p.refresh(ctx); ok {
			count = freshCount
		}
	}

	s.Intelligence.IPSetCount = count
}

func (p *IPSetProvider) refresh(parent context.Context) (int, bool) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, p.timeout)
	defer cancel()

	var (
		out   []byte
		err   error
		count int
	)
	if p.nftTable != "" {
		out, err = p.exec(ctx, "nft", "list", "set", "inet", p.nftTable, p.setName)
		if err != nil {
			return 0, false
		}
		count = parseNFTSetCount(out)
	} else {
		out, err = p.exec(ctx, "ipset", "list", p.setName)
		if err != nil {
			return 0, false
		}
		count = parseIPSetCount(out)
	}

	p.mu.Lock()
	p.count = count
	p.lastUpdate = time.Now()
	p.mu.Unlock()

	return count, true
}

func parseIPSetCount(out []byte) int {
	scanner := bufio.NewScanner(bytes.NewReader(out))
	inMembers := false
	memberCount := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "Number of entries:"):
			if n, err := strconv.Atoi(lastField(line)); err == nil {
				return n
			}
		case line == "Members:":
			inMembers = true
		case inMembers && line != "":
			memberCount++
		}
	}
	return memberCount
}

func parseNFTSetCount(out []byte) int {
	text := string(out)
	start := strings.Index(text, "elements = {")
	if start < 0 {
		return 0
	}
	rest := text[start+len("elements = {"):]
	end := strings.IndexByte(rest, '}')
	if end >= 0 {
		rest = rest[:end]
	}
	count := 0
	for _, part := range strings.Split(rest, ",") {
		if strings.TrimSpace(part) != "" {
			count++
		}
	}
	return count
}

func lastField(line string) string {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}
