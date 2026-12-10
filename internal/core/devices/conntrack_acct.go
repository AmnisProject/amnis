// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package devices

import (
	"bufio"
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
)

// DefaultConntrackPath is the Linux procfs table carrying per-flow netfilter byte counters.
const DefaultConntrackPath = "/proc/net/nf_conntrack"

type ctFlowKey struct {
	proto string
	src   string
	sport string
	dst   string
	dport string
}

type ctFlowState struct {
	tx   uint64
	rx   uint64
	seen uint64
}

type ctParsedFlow struct {
	key ctFlowKey
	mac string
	tx  uint64
	rx  uint64
}

// ConntrackAccountant accumulates per-device VPN traffic from /proc/net/nf_conntrack
// for flows marked with Amnis PBR fwmarks (0x64..0x73 / decimal 100..115).
// KeeneticOS FastNAT/PPE bypasses iptables filter/FORWARD rules but keeps updating
// nf_conntrack byte counters accurately with zero throughput overhead.
type ConntrackAccountant struct {
	mu          sync.Mutex
	path        string
	minMark     uint32
	maxMark     uint32
	gen         uint64
	lastSampled time.Time
	flows       map[ctFlowKey]ctFlowState
	totals      map[string]TrafficStats
}

// NewConntrackAccountant constructs a conntrack VPN traffic accumulator for path.
// If path is empty, DefaultConntrackPath is used.
func NewConntrackAccountant(path string) *ConntrackAccountant {
	if path == "" {
		path = DefaultConntrackPath
	}
	return &ConntrackAccountant{
		path:    path,
		minMark: config.DefaultFwmark,
		maxMark: config.DefaultFwmark + config.MaxRouteID - 1,
		flows:   make(map[ctFlowKey]ctFlowState, 128),
		totals:  make(map[string]TrafficStats, 32),
	}
}

// Available reports whether the conntrack procfs file exists and is readable.
func (c *ConntrackAccountant) Available() bool {
	f, err := os.Open(c.path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// RunLoop periodically samples conntrack until ctx is canceled so short-lived VPN flows
// are accumulated even while WebUI is closed.
func (c *ConntrackAccountant) RunLoop(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	_ = c.Sample()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = c.Sample()
		}
	}
}

// SyncDeviceAccounting is a no-op because conntrack tracks all LAN clients natively.
func (c *ConntrackAccountant) SyncDeviceAccounting(_ context.Context, _ []string) error {
	return nil
}

// ReadDeviceAccounting refreshes conntrack deltas (throttled to 1s) and returns cumulative
// VPN RX/TX byte totals keyed by normalized MAC address (or LAN IP when mac= is absent).
func (c *ConntrackAccountant) ReadDeviceAccounting(_ context.Context) (map[string]TrafficStats, error) {
	c.mu.Lock()
	stale := time.Since(c.lastSampled) >= time.Second
	c.mu.Unlock()
	if stale {
		if err := c.Sample(); err != nil {
			return nil, err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]TrafficStats, len(c.totals))
	for k, v := range c.totals {
		out[k] = v
	}
	return out, nil
}

// Sample reads the conntrack table once and folds byte deltas for Amnis-marked flows into totals.
func (c *ConntrackAccountant) Sample() error {
	f, err := os.Open(c.path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return c.sampleReader(f)
}

func (c *ConntrackAccountant) sampleReader(r io.Reader) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.gen++
	gen := c.gen
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 8*1024), 64*1024)
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, " mark=") || strings.Contains(line, " mark=0 ") {
			continue
		}
		flow, ok := parseConntrackLine(line, c.minMark, c.maxMark)
		if !ok {
			continue
		}
		var dtx, drx uint64
		if prev, exists := c.flows[flow.key]; exists {
			if flow.tx >= prev.tx {
				dtx = flow.tx - prev.tx
			} else {
				dtx = flow.tx
			}
			if flow.rx >= prev.rx {
				drx = flow.rx - prev.rx
			} else {
				drx = flow.rx
			}
		} else {
			dtx = flow.tx
			drx = flow.rx
		}
		c.flows[flow.key] = ctFlowState{tx: flow.tx, rx: flow.rx, seen: gen}
		if dtx > 0 || drx > 0 {
			devKey := flow.mac
			if devKey == "" {
				devKey = flow.key.src
			}
			st := c.totals[devKey]
			st.VPNTxBytes += dtx
			st.VPNRxBytes += drx
			c.totals[devKey] = st
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	for k, st := range c.flows {
		if st.seen != gen {
			delete(c.flows, k)
		}
	}
	c.lastSampled = time.Now()
	return nil
}

func parseConntrackLine(line string, minMark, maxMark uint32) (ctParsedFlow, bool) {
	fields := strings.Fields(line)
	if len(fields) < 10 || fields[0] != "ipv4" {
		return ctParsedFlow{}, false
	}
	var out ctParsedFlow
	out.key.proto = fields[2]
	var bytesSeen int
	var markMatched bool

	for _, tok := range fields[4:] {
		switch {
		case strings.HasPrefix(tok, "src=") && out.key.src == "":
			out.key.src = tok[4:]
		case strings.HasPrefix(tok, "dst=") && out.key.dst == "":
			out.key.dst = tok[4:]
		case strings.HasPrefix(tok, "sport=") && out.key.sport == "":
			out.key.sport = tok[6:]
		case strings.HasPrefix(tok, "dport=") && out.key.dport == "":
			out.key.dport = tok[6:]
		case strings.HasPrefix(tok, "bytes="):
			val, err := strconv.ParseUint(tok[6:], 10, 64)
			if err == nil {
				bytesSeen++
				if bytesSeen == 1 {
					out.tx = val
				} else if bytesSeen == 2 {
					out.rx = val
				}
			}
		case strings.HasPrefix(tok, "mark="):
			v, err := strconv.ParseUint(tok[5:], 0, 32)
			if err == nil {
				low := uint32(v) & 0xff
				if low >= minMark && low <= maxMark {
					markMatched = true
				}
			}
		case strings.HasPrefix(tok, "mac=") && out.mac == "":
			if norm, err := config.NormalizeMAC(tok[4:]); err == nil {
				out.mac = norm
			}
		}
	}
	if !markMatched || out.key.src == "" || out.key.src == "127.0.0.1" {
		return ctParsedFlow{}, false
	}
	return out, true
}
