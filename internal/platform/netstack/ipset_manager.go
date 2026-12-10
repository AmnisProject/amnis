// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"syscall"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

// DefaultIPSetMaxElem supports large community CIDR + snooped IP lists on 128 MB routers.
const DefaultIPSetMaxElem uint32 = 131072

// ipsetBackend abstracts vishvananda/netlink IPSet operations for hermetic unit testing.
type ipsetBackend interface {
	Create(name, setType string, opts *netlink.IpsetCreateOptions) error
	Destroy(name string) error
	Flush(name string) error
	Add(name string, entry *netlink.IPSetEntry) error
	Del(name string, entry *netlink.IPSetEntry) error
	List(name string) (*netlink.IPSetResult, error)
}

type netlinkIPSetBackend struct{}

func (netlinkIPSetBackend) Create(name, setType string, opts *netlink.IpsetCreateOptions) error {
	return netlink.IpsetCreate(name, setType, *opts)
}

func (netlinkIPSetBackend) Destroy(name string) error { return netlink.IpsetDestroy(name) }
func (netlinkIPSetBackend) Flush(name string) error   { return netlink.IpsetFlush(name) }
func (netlinkIPSetBackend) Add(name string, entry *netlink.IPSetEntry) error {
	return netlink.IpsetAdd(name, entry)
}

func (netlinkIPSetBackend) Del(name string, entry *netlink.IPSetEntry) error {
	return netlink.IpsetDel(name, entry)
}

func (netlinkIPSetBackend) List(name string) (*netlink.IPSetResult, error) {
	return netlink.IpsetList(name)
}

// ipsetManager implements IPSetManager over vishvananda/netlink (Protocol 6, Kernel 4.9 compatible).
type ipsetManager struct {
	log     *logger.Logger
	mu      sync.Mutex
	backend ipsetBackend
}

// NewIPSetManager creates a Netlink-backed IPSet manager supporting hash:net (IPv4 + CIDR) and hash:ip.
func NewIPSetManager(l *logger.Logger) IPSetManager {
	return &ipsetManager{
		log:     l.WithComponent("ipset-manager"),
		backend: netlinkIPSetBackend{},
	}
}

// Create idempotently ensures the IPSet exists in the kernel (Revision 1 for Kernel 4.9 stability).
func (m *ipsetManager) Create(ctx context.Context, name, setType string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if setType == "" {
		setType = "hash:net"
	}

	opts := netlink.IpsetCreateOptions{
		Replace:     true,
		Family:      unix.AF_INET,
		Revision:    1,
		MaxElements: DefaultIPSetMaxElem,
	}

	err := m.backend.Create(name, setType, &opts)
	if err != nil && errors.Is(err, nl.IPSetError(nl.IPSET_ERR_FIND_TYPE)) {
		opts.Revision = 0
		err = m.backend.Create(name, setType, &opts)
	}
	if err != nil {
		if isIPSetExistsErr(err) {
			m.log.Debug("ipset already exists in kernel", slog.String(logger.KeyName, name))
			return nil
		}
		return fmt.Errorf("ipset: create %s (%s): %w", name, setType, err)
	}

	m.log.Info("ipset created via netlink",
		slog.String(logger.KeyOp, logger.OpIPSetCreate),
		slog.String(logger.KeyName, name))
	return nil
}

// Add inserts an IPv4 address or CIDR prefix into the kernel IPSet.
func (m *ipsetManager) Add(ctx context.Context, name, entry string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ipEntry, err := parseIPSetEntry(entry)
	if err != nil {
		return fmt.Errorf("ipset: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.backend.Add(name, ipEntry); err != nil && !isIPSetExistsErr(err) {
		return fmt.Errorf("ipset: add %s to %s: %w", entry, name, err)
	}
	return nil
}

// AddBatch inserts multiple IPv4 addresses or CIDR prefixes, honoring ctx cancellation.
func (m *ipsetManager) AddBatch(ctx context.Context, name string, entries []string) error {
	if len(entries) == 0 {
		return nil
	}

	parsed := make([]*netlink.IPSetEntry, 0, len(entries))
	for _, raw := range entries {
		e, err := parseIPSetEntry(raw)
		if err != nil {
			return fmt.Errorf("ipset: invalid entry %q: %w", raw, err)
		}
		parsed = append(parsed, e)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	for i, e := range parsed {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := m.backend.Add(name, e); err != nil && !isIPSetExistsErr(err) {
			return fmt.Errorf("ipset: add %s to %s: %w", entries[i], name, err)
		}
	}
	return nil
}

// Delete removes an IPv4 address or CIDR prefix from the kernel IPSet.
func (m *ipsetManager) Delete(ctx context.Context, name, entry string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ipEntry, err := parseIPSetEntry(entry)
	if err != nil {
		return fmt.Errorf("ipset: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.backend.Del(name, ipEntry); err != nil && !errors.Is(err, syscall.ENOENT) && !isIPSetExistsErr(err) {
		return fmt.Errorf("ipset: delete %s from %s: %w", entry, name, err)
	}
	return nil
}

// Flush clears all entries from the named IPSet.
func (m *ipsetManager) Flush(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.backend.Flush(name)
}

// Destroy removes the named IPSet from the kernel (ignores ENOENT).
func (m *ipsetManager) Destroy(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	err := m.backend.Destroy(name)
	if errors.Is(err, syscall.ENOENT) {
		return nil
	}
	return err
}

// List returns all IPv4/CIDR entries currently stored in the named IPSet.
func (m *ipsetManager) List(ctx context.Context, name string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	res, err := m.backend.List(name)
	if err != nil {
		return nil, fmt.Errorf("ipset: list %s: %w", name, err)
	}
	return formatIPSetEntries(res.Entries), nil
}

// Exists checks whether the named IPSet exists in the kernel.
func (m *ipsetManager) Exists(ctx context.Context, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	_, err := m.backend.List(name)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
