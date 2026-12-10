// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRunner struct {
	out   []byte
	err   error
	calls atomic.Int64
}

func (f *fakeRunner) Run(_ context.Context, _ string, _ ...string) ([]byte, error) {
	f.calls.Add(1)
	return f.out, f.err
}

func TestIPSetProvider_ID(t *testing.T) {
	t.Parallel()
	p := NewIPSetProvider(DefaultExec, "amnis_unlock")
	if got := p.ID(); got != "ipset" {
		t.Errorf("ID() = %q, want ipset", got)
	}
}

func TestIPSetProvider_Provide_ParsesOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		output    string
		wantCount int
	}{
		{
			name: "populated set",
			output: "Name: amnis_unlock\n" +
				"Type: hash:net\n" +
				"Number of entries: 42\n" +
				"Members:\n1.2.3.4\n",
			wantCount: 42,
		},
		{
			name:      "empty set",
			output:    "Name: amnis_unlock\nNumber of entries: 0\n",
			wantCount: 0,
		},
		{
			name: "revision 1 counts Members",
			output: "Name: amnis_unlock\nType: hash:net\nRevision: 1\nMembers:\n" +
				"198.51.100.2\n198.51.100.3\n198.51.100.4\n",
			wantCount: 3,
		},
		{
			name:      "malformed entries",
			output:    "Number of entries: many\n",
			wantCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			runner := &fakeRunner{out: []byte(tt.output)}
			p := NewIPSetProvider(runner.Run, "amnis_unlock")
			snap := &Snapshot{}
			p.Provide(context.Background(), snap)
			if snap.Intelligence.IPSetCount != tt.wantCount {
				t.Errorf("IPSetCount = %d, want %d", snap.Intelligence.IPSetCount, tt.wantCount)
			}
		})
	}
}

func TestIPSetProvider_TTLCachingAndErrorRetention(t *testing.T) {
	t.Parallel()
	runner := &fakeRunner{out: []byte("Number of entries: 5\n")}
	p := NewIPSetProvider(runner.Run, "amnis_unlock")
	p.ttl = 1 * time.Hour

	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	for i := 0; i < 4; i++ {
		p.Provide(context.Background(), snap)
	}
	if runner.calls.Load() != 1 || snap.Intelligence.IPSetCount != 5 {
		t.Fatalf("expected 1 cached exec with count=5, got calls=%d count=%d", runner.calls.Load(), snap.Intelligence.IPSetCount)
	}

	p.ttl = 1 * time.Millisecond
	runner.err = errors.New("ipset unavailable")
	runner.out = nil
	time.Sleep(3 * time.Millisecond)

	p.Provide(context.Background(), snap)
	if snap.Intelligence.IPSetCount != 5 {
		t.Errorf("after exec error IPSetCount = %d, want retained 5", snap.Intelligence.IPSetCount)
	}
}

func TestNFTSetProvider_Provide_ParsesOutput(t *testing.T) {
	t.Parallel()
	nftOut := `table inet amnis {
	set amnis_unlock {
		type ipv4_addr
		flags interval
		auto-merge
		elements = { 198.51.100.1, 198.51.100.10-198.51.100.20,
			     203.0.113.0/24 }
	}
}
`
	runner := &fakeRunner{out: []byte(nftOut)}
	p := NewNFTSetProvider(runner.Run, "amnis", "amnis_unlock")
	snap := &Snapshot{}
	p.Provide(context.Background(), snap)
	if snap.Intelligence.IPSetCount != 3 {
		t.Fatalf("IPSetCount = %d, want 3", snap.Intelligence.IPSetCount)
	}
}
