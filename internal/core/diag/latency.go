// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package diag

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"golang.org/x/sys/unix"
)

// LatencyTargetResult reports a single TCP RTT probe through the active VPN tunnel.
type LatencyTargetResult struct {
	LatencyMs int64  `json:"latency_ms"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

// TunnelLatencyReport aggregates multi-target latency and exit metadata measured over a VPN interface.
type TunnelLatencyReport struct {
	Iface     string                `json:"iface"`
	ExitIP    string                `json:"exit_ip,omitempty"`
	Location  string                `json:"location,omitempty"`
	Colo      string                `json:"colo,omitempty"`
	CheckedAt string                `json:"checked_at"`
	Targets   []LatencyTargetResult `json:"targets"`
}

type latencyTarget struct {
	name string
	addr string
}

var defaultLatencyTargets = []latencyTarget{
	{name: "Cloudflare", addr: "1.1.1.1:443"},
	{name: "Google", addr: "8.8.8.8:443"},
	{name: "YouTube", addr: "youtube.com:443"},
}

// ProbeTunnelLatency measures TCP handshake RTT to a fixed set of popular endpoints
// strictly bound to ifaceName via SO_BINDTODEVICE, plus exit IP/geo via Cloudflare trace.
func ProbeTunnelLatency(ctx context.Context, ifaceName string) (TunnelLatencyReport, error) {
	ifaceName = strings.TrimSpace(ifaceName)
	report := TunnelLatencyReport{
		Iface:     ifaceName,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if ifaceName == "" {
		return report, errors.New("no active VPN tunnel interface detected")
	}
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil || (iface.Flags&net.FlagUp) == 0 {
		return report, fmt.Errorf("tunnel interface %s is not up", ifaceName)
	}

	probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	dialer := boundTunnelDialer(ifaceName, 4*time.Second)
	results := make([]LatencyTargetResult, len(defaultLatencyTargets))

	var (
		wg       sync.WaitGroup
		exitIP   string
		location string
		colo     string
	)
	for i, tgt := range defaultLatencyTargets {
		wg.Go(func() {
			results[i] = probeTCPTarget(probeCtx, dialer, tgt)
		})
	}
	wg.Go(func() {
		exitIP, location, colo = fetchBoundTraceMeta(probeCtx, dialer)
	})
	wg.Wait()

	report.ExitIP = exitIP
	report.Location = location
	report.Colo = colo
	report.Targets = results
	return report, nil
}

func boundTunnelDialer(ifaceName string, timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout: timeout,
		Control: func(_, _ string, c syscall.RawConn) error {
			var bindErr error
			if err := c.Control(func(fd uintptr) {
				// Mark probe sockets with Amnis fwmark so strict Table=off PBR rules route via the tunnel table.
				_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_MARK, int(config.DefaultFwmark))
				bindErr = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, ifaceName)
			}); err != nil {
				return err
			}
			return bindErr
		},
	}
}

func probeTCPTarget(ctx context.Context, dialer *net.Dialer, tgt latencyTarget) LatencyTargetResult {
	host, _, _ := net.SplitHostPort(tgt.addr)
	res := LatencyTargetResult{Name: tgt.name, Host: host}
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	start := time.Now()
	conn, err := dialer.DialContext(tCtx, "tcp4", tgt.addr)
	elapsed := time.Since(start)
	if err != nil {
		res.Error = shortDialErr(err)
		return res
	}
	_ = conn.Close()
	res.OK = true
	res.LatencyMs = max(1, elapsed.Milliseconds())
	return res
}

func fetchBoundTraceMeta(ctx context.Context, dialer *net.Dialer) (ipStr, locStr, coloStr string) {
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: 4 * time.Second,
		DisableKeepAlives:   true,
	}
	defer transport.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://1.1.1.1/cdn-cgi/trace", http.NoBody)
	if err != nil {
		return "", "", ""
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", "", ""
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", "", ""
	}
	return parseTraceMeta(string(out))
}

func parseTraceMeta(body string) (ipStr, locStr, coloStr string) {
	for line := range strings.SplitSeq(body, "\n") {
		if v, ok := strings.CutPrefix(line, "ip="); ok {
			ipStr = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "loc="); ok {
			locStr = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "colo="); ok {
			coloStr = strings.TrimSpace(v)
		}
	}
	return ipStr, locStr, coloStr
}

func shortDialErr(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	return err.Error()
}
