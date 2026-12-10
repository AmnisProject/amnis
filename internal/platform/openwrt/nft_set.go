// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/netstack"
)

const nftBatchChunkSize = 512

var _ netstack.IPSetManager = (*NFTSetManager)(nil)

// NFTSetManager implements netstack.IPSetManager over native OpenWrt nftables
// interval sets (`type ipv4_addr; flags interval; auto-merge;`) inside `table inet amnis`.
type NFTSetManager struct {
	mu    sync.Mutex
	log   *logger.Logger
	exec  Commander
	table string
}

// NewNFTSetManager constructs an nftables-backed IPSetManager for OpenWrt fw4.
func NewNFTSetManager(l *logger.Logger) *NFTSetManager {
	if l == nil {
		l = logger.NewDiscard()
	}
	return &NFTSetManager{
		log:   l.WithComponent("openwrt-nftset"),
		exec:  realCommander{},
		table: NFTTableName,
	}
}

func (m *NFTSetManager) setDefinition(setType string) string {
	switch strings.ToLower(strings.TrimSpace(setType)) {
	case "ether_addr", "hash:mac":
		return "type ether_addr;"
	default:
		return "type ipv4_addr; flags interval; auto-merge;"
	}
}

// Create idempotently ensures `table inet amnis` and the requested named set exist.
func (m *NFTSetManager) Create(ctx context.Context, name, setType string) error {
	if !isValidNFTIdent(name) {
		return fmt.Errorf("nftset: invalid set name %q", name)
	}
	script := fmt.Sprintf("add table inet %s\nadd set inet %s %s { %s }\n",
		m.table, m.table, name, m.setDefinition(setType))
	m.mu.Lock()
	_, err := m.exec.RunStdin(ctx, script, "nft", "-f", "-")
	m.mu.Unlock()
	if err != nil {
		return fmt.Errorf("nftset: create %s: %w", name, err)
	}
	m.log.Info("ensured nftables set",
		slog.String(logger.KeyOp, logger.OpIPSetCreate),
		slog.String(logger.KeySet, name))
	return nil
}

// Destroy deletes the named set from `table inet amnis` if it exists.
func (m *NFTSetManager) Destroy(ctx context.Context, name string) error {
	if !isValidNFTIdent(name) {
		return fmt.Errorf("nftset: invalid set name %q", name)
	}
	m.mu.Lock()
	_, err := m.exec.Run(ctx, "nft", "delete", "set", "inet", m.table, name)
	m.mu.Unlock()
	if err != nil && !isNFTNotFound(err) {
		return fmt.Errorf("nftset: destroy %s: %w", name, err)
	}
	return nil
}

// Add inserts a single IPv4 address or CIDR into the named nftables set.
func (m *NFTSetManager) Add(ctx context.Context, name, entry string) error {
	return m.AddBatch(ctx, name, []string{entry})
}

// AddBatch validates, deduplicates, and atomically inserts IPv4 addresses/CIDRs in chunks.
func (m *NFTSetManager) AddBatch(ctx context.Context, name string, entries []string) error {
	if !isValidNFTIdent(name) {
		return fmt.Errorf("nftset: invalid set name %q", name)
	}
	if len(entries) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(entries))
	clean := make([]string, 0, len(entries))
	for _, raw := range entries {
		norm, ok := normalizeIPv4Entry(raw)
		if !ok {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		clean = append(clean, norm)
	}
	if len(clean) == 0 {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for i := 0; i < len(clean); i += nftBatchChunkSize {
		end := min(i+nftBatchChunkSize, len(clean))
		chunk := clean[i:end]
		var b strings.Builder
		fmt.Fprintf(&b, "add table inet %s\n", m.table)
		fmt.Fprintf(&b, "add set inet %s %s { type ipv4_addr; flags interval; auto-merge; }\n", m.table, name)
		fmt.Fprintf(&b, "add element inet %s %s { %s }\n", m.table, name, strings.Join(chunk, ", "))
		if _, err := m.exec.RunStdin(ctx, b.String(), "nft", "-f", "-"); err != nil {
			return fmt.Errorf("nftset: add batch %s (%d entries): %w", name, len(chunk), err)
		}
	}
	return nil
}

// Delete removes a single IPv4 address or CIDR from the named nftables set.
func (m *NFTSetManager) Delete(ctx context.Context, name, entry string) error {
	if !isValidNFTIdent(name) {
		return fmt.Errorf("nftset: invalid set name %q", name)
	}
	norm, ok := normalizeIPv4Entry(entry)
	if !ok {
		return fmt.Errorf("nftset: invalid IPv4 entry %q", entry)
	}
	script := fmt.Sprintf("delete element inet %s %s { %s }\n", m.table, name, norm)
	m.mu.Lock()
	_, err := m.exec.RunStdin(ctx, script, "nft", "-f", "-")
	m.mu.Unlock()
	if err != nil && !isNFTNotFound(err) {
		return fmt.Errorf("nftset: delete %s from %s: %w", norm, name, err)
	}
	return nil
}

// Flush removes all elements from the named nftables set without deleting the set itself.
func (m *NFTSetManager) Flush(ctx context.Context, name string) error {
	if !isValidNFTIdent(name) {
		return fmt.Errorf("nftset: invalid set name %q", name)
	}
	m.mu.Lock()
	_, err := m.exec.Run(ctx, "nft", "flush", "set", "inet", m.table, name)
	m.mu.Unlock()
	if err != nil && !isNFTNotFound(err) {
		return fmt.Errorf("nftset: flush %s: %w", name, err)
	}
	m.log.Info("flushed nftables set",
		slog.String(logger.KeyOp, logger.OpIPSetFlush),
		slog.String(logger.KeySet, name))
	return nil
}

// List parses `nft list set inet amnis <name>` and returns all active elements.
func (m *NFTSetManager) List(ctx context.Context, name string) ([]string, error) {
	if !isValidNFTIdent(name) {
		return nil, fmt.Errorf("nftset: invalid set name %q", name)
	}
	m.mu.Lock()
	out, err := m.exec.Run(ctx, "nft", "list", "set", "inet", m.table, name)
	m.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("nftset: list %s: %w", name, err)
	}
	return parseNFTSetElements(string(out)), nil
}

// Exists checks whether the named set currently exists inside `table inet amnis`.
func (m *NFTSetManager) Exists(ctx context.Context, name string) (bool, error) {
	if !isValidNFTIdent(name) {
		return false, fmt.Errorf("nftset: invalid set name %q", name)
	}
	m.mu.Lock()
	_, err := m.exec.Run(ctx, "nft", "list", "set", "inet", m.table, name)
	m.mu.Unlock()
	if err != nil {
		if isNFTNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("nftset: exists %s: %w", name, err)
	}
	return true, nil
}

func parseNFTSetElements(raw string) []string {
	start := strings.Index(raw, "elements = {")
	if start < 0 {
		return nil
	}
	rest := raw[start+len("elements = {"):]
	if end := strings.IndexByte(rest, '}'); end >= 0 {
		rest = rest[:end]
	}
	parts := strings.Split(rest, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func isNFTNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such file or directory") ||
		strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "could not process rule: no such")
}
