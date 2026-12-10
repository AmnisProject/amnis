// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package netstack

import (
	"context"
	"net"
	"syscall"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/vishvananda/netlink"
)

type fakeIPSetBackend struct {
	sets       map[string]string
	entries    map[string][]*netlink.IPSetEntry
	lastOpts   netlink.IpsetCreateOptions
	destroyCnt int
	flushCnt   int
}

func newFakeIPSetBackend() *fakeIPSetBackend {
	return &fakeIPSetBackend{
		sets:    make(map[string]string),
		entries: make(map[string][]*netlink.IPSetEntry),
	}
}

func (f *fakeIPSetBackend) Create(name, setType string, opts *netlink.IpsetCreateOptions) error {
	f.sets[name] = setType
	f.lastOpts = *opts
	return nil
}

func (f *fakeIPSetBackend) Destroy(name string) error {
	if _, ok := f.sets[name]; !ok {
		return syscall.ENOENT
	}
	delete(f.sets, name)
	delete(f.entries, name)
	f.destroyCnt++
	return nil
}

func (f *fakeIPSetBackend) Flush(name string) error {
	f.entries[name] = nil
	f.flushCnt++
	return nil
}

func (f *fakeIPSetBackend) Add(name string, entry *netlink.IPSetEntry) error {
	f.entries[name] = append(f.entries[name], entry)
	return nil
}

func (f *fakeIPSetBackend) Del(name string, _ *netlink.IPSetEntry) error {
	if _, ok := f.sets[name]; !ok {
		return syscall.ENOENT
	}
	return nil
}

func (f *fakeIPSetBackend) List(name string) (*netlink.IPSetResult, error) {
	if _, ok := f.sets[name]; !ok {
		return nil, syscall.ENOENT
	}
	res := &netlink.IPSetResult{SetName: name, TypeName: f.sets[name]}
	for _, e := range f.entries[name] {
		res.Entries = append(res.Entries, *e)
	}
	return res, nil
}

func TestIPSetManager_HashNetCIDRAndLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	fb := newFakeIPSetBackend()
	mgr := &ipsetManager{log: logger.NewDiscard(), backend: fb}

	exists, err := mgr.Exists(ctx, "amnis_unlock")
	if err != nil || exists {
		t.Fatalf("Exists before create: exists=%v err=%v", exists, err)
	}

	if err = mgr.Create(ctx, "amnis_unlock", "hash:net"); err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if fb.sets["amnis_unlock"] != "hash:net" || fb.lastOpts.Revision != 1 {
		t.Fatalf("unexpected create options: type=%q opts=%+v", fb.sets["amnis_unlock"], fb.lastOpts)
	}

	exists, err = mgr.Exists(ctx, "amnis_unlock")
	if err != nil || !exists {
		t.Fatalf("Exists after create: exists=%v err=%v", exists, err)
	}

	if err = mgr.AddBatch(ctx, "amnis_unlock", []string{"1.1.1.1", "198.51.100.0/24", "203.0.113.5/32"}); err != nil {
		t.Fatalf("AddBatch failed: %v", err)
	}

	listed, err := mgr.List(ctx, "amnis_unlock")
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(listed) != 3 || listed[0] != "1.1.1.1" || listed[1] != "198.51.100.0/24" || listed[2] != "203.0.113.5" {
		t.Errorf("unexpected List output: %v", listed)
	}

	if err = mgr.Add(ctx, "amnis_unlock", "0.0.0.0/0"); err == nil {
		t.Error("expected /0 CIDR to be rejected")
	}
	if err = mgr.Add(ctx, "amnis_unlock", "2001:db8::1"); err == nil {
		t.Error("expected IPv6 entry to be rejected")
	}

	if err = mgr.Flush(ctx, "amnis_unlock"); err != nil || fb.flushCnt != 1 {
		t.Errorf("Flush failed: err=%v cnt=%d", err, fb.flushCnt)
	}
	if err = mgr.Destroy(ctx, "amnis_unlock"); err != nil || fb.destroyCnt != 1 {
		t.Errorf("Destroy failed: err=%v cnt=%d", err, fb.destroyCnt)
	}
	// Destroy on missing set is idempotent.
	if err = mgr.Destroy(ctx, "amnis_unlock"); err != nil {
		t.Errorf("second Destroy should ignore ENOENT, got %v", err)
	}

	// Verify entry parsing keeps IPv4 4-byte representation.
	e, err := parseIPSetEntry("198.51.100.0/24")
	if err != nil || !e.IP.Equal(net.IPv4(198, 51, 100, 0)) || e.CIDR != 24 {
		t.Fatalf("parseIPSetEntry(CIDR) = %+v, err=%v", e, err)
	}
}
