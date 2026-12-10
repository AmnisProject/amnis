// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package openwrt

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

type fakeCall struct {
	name  string
	args  []string
	stdin string
}

type fakeCommander struct {
	mu      sync.Mutex
	calls   []fakeCall
	handler func(name string, args []string, stdin string) ([]byte, error)
}

func (f *fakeCommander) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{name: name, args: append([]string(nil), args...)})
	h := f.handler
	f.mu.Unlock()
	if h != nil {
		return h(name, args, "")
	}
	return nil, nil
}

func (f *fakeCommander) RunStdin(_ context.Context, stdin, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{name: name, args: append([]string(nil), args...), stdin: stdin})
	h := f.handler
	f.mu.Unlock()
	if h != nil {
		return h(name, args, stdin)
	}
	return nil, nil
}

func TestNFTSetManager_CreateAndAddBatch(t *testing.T) {
	t.Parallel()
	fc := &fakeCommander{}
	mgr := NewNFTSetManager(logger.NewDiscard())
	mgr.exec = fc

	ctx := context.Background()
	if err := mgr.Create(ctx, "amnis_unlock", "hash:net"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(fc.calls) != 1 || !strings.Contains(fc.calls[0].stdin, "flags interval; auto-merge;") {
		t.Fatalf("unexpected Create script: %+v", fc.calls)
	}

	// AddBatch must deduplicate, strip IPv6 / invalid entries, and normalize /32.
	entries := []string{"198.51.100.1", "198.51.100.1/32", "203.0.113.0/24", "2001:db8::1", "bad-ip"}
	if err := mgr.AddBatch(ctx, "amnis_unlock", entries); err != nil {
		t.Fatalf("AddBatch: %v", err)
	}
	last := fc.calls[len(fc.calls)-1]
	want := "add element inet amnis amnis_unlock { 198.51.100.1, 203.0.113.0/24 }"
	if !strings.Contains(last.stdin, want) {
		t.Fatalf("expected %q in nft batch script, got:\n%s", want, last.stdin)
	}
}

func TestNFTSetManager_RejectsInvalidIdent(t *testing.T) {
	t.Parallel()
	mgr := NewNFTSetManager(logger.NewDiscard())
	mgr.exec = &fakeCommander{}

	if err := mgr.Create(context.Background(), "bad; drop table", "hash:net"); err == nil {
		t.Fatal("expected error for invalid set identifier")
	}
}

func TestNFTSetManager_ListAndExists(t *testing.T) {
	t.Parallel()
	nftOut := `table inet amnis {
	set amnis_unlock {
		type ipv4_addr
		flags interval
		auto-merge
		elements = { 198.51.100.1,
			     203.0.113.0/24 }
	}
}
`
	fc := &fakeCommander{
		handler: func(name string, args []string, _ string) ([]byte, error) {
			if name == "nft" && len(args) >= 5 && args[4] == "missing_set" {
				return nil, errors.New("Error: No such file or directory")
			}
			if name == "nft" && len(args) >= 5 && args[4] == "denied_set" {
				return nil, errors.New("Operation not permitted")
			}
			return []byte(nftOut), nil
		},
	}
	mgr := NewNFTSetManager(logger.NewDiscard())
	mgr.exec = fc

	got, err := mgr.List(context.Background(), "amnis_unlock")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 || got[0] != "198.51.100.1" || got[1] != "203.0.113.0/24" {
		t.Fatalf("unexpected List output: %v", got)
	}

	ok, err := mgr.Exists(context.Background(), "amnis_unlock")
	if err != nil || !ok {
		t.Fatalf("Exists(amnis_unlock) = %v, %v; want true, nil", ok, err)
	}
	ok, err = mgr.Exists(context.Background(), "missing_set")
	if err != nil || ok {
		t.Fatalf("Exists(missing_set) = %v, %v; want false, nil", ok, err)
	}
	ok, err = mgr.Exists(context.Background(), "denied_set")
	if err == nil || ok {
		t.Fatalf("Exists(denied_set) = %v, %v; want false, non-nil error", ok, err)
	}
}
