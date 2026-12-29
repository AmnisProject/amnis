// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"cmp"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/dns"
)

const maxQueryLogTailBytes = 256 * 1024

// DNSInspectorContext reports segment and hydration diagnostics for the Live DNS Inspector UI.
type DNSInspectorContext struct {
	AnchorInterface       string   `json:"anchor_interface,omitempty"`
	AnchorCIDRs           []string `json:"anchor_cidrs,omitempty"`
	ActiveClientsOnAnchor int      `json:"active_clients_on_anchor"`
	ClientRemoteIP        string   `json:"client_remote_ip,omitempty"`
	ClientInAnchor        bool     `json:"client_in_anchor"`
	Hydrated              bool     `json:"hydrated"`
}

func newHydratedBroker(cfg *Deps, defaultLogPath string) *SSEBroker {
	b := NewSSEBroker()
	if cfg == nil || cfg.SetupMode {
		return b
	}
	path := cmp.Or(cfg.QueryLogPath, defaultLogPath)
	if events := hydrateRecentDNSFromLog(path, 2000); len(events) > 0 {
		b.Hydrate(events)
		if cfg.DNSBridge != nil {
			cfg.DNSBridge.HydrateClientStats(events)
		}
	}
	return b
}

// hydrateRecentDNSFromLog reads up to the tail 256 KiB of amnis-queries.log and parses the
// last maxEvents logfmt entries (component=dns-query) in chronological (oldest-first) order.
func hydrateRecentDNSFromLog(path string, maxEvents int) []dns.QueryEvent {
	if path == "" || maxEvents <= 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return nil
	}
	offset := max(int64(0), info.Size()-maxQueryLogTailBytes)
	if offset > 0 {
		if _, seekErr := f.Seek(offset, io.SeekStart); seekErr != nil {
			return nil
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxQueryLogTailBytes))
	if err != nil || len(raw) == 0 {
		return nil
	}
	if offset > 0 {
		if idx := bytes.IndexByte(raw, '\n'); idx >= 0 {
			raw = raw[idx+1:]
		}
	}
	lines := bytes.Split(raw, []byte{'\n'})
	events := make([]dns.QueryEvent, 0, min(len(lines), maxEvents))
	for _, line := range lines {
		if ev, ok := parseDNSQueryLogLine(string(line)); ok {
			events = append(events, ev)
		}
	}
	if len(events) > maxEvents {
		events = events[len(events)-maxEvents:]
	}
	return events
}

func parseDNSQueryLogLine(line string) (dns.QueryEvent, bool) {
	line = strings.TrimSpace(line)
	if line == "" || !strings.Contains(line, "component=dns-query") {
		return dns.QueryEvent{}, false
	}
	fields := parseLogfmtLine(line)
	domain := strings.TrimSuffix(strings.TrimSpace(fields["domain"]), ".")
	if fields["component"] != "dns-query" || domain == "" {
		return dns.QueryEvent{}, false
	}
	ts, err := time.Parse(time.RFC3339Nano, fields["time"])
	if err != nil {
		ts, _ = time.Parse(time.RFC3339, fields["time"])
	}
	var tookUs int64
	if d, dErr := time.ParseDuration(fields["took"]); dErr == nil && d >= 0 {
		tookUs = d.Microseconds()
	}
	proto := "udp"
	if fields["op"] == "dns-snoop-tcp" {
		proto = "tcp"
	}
	var ips []string
	for ip := range strings.SplitSeq(strings.TrimSpace(fields["ips"]), ",") {
		if t := strings.TrimSpace(ip); t != "" {
			ips = append(ips, t)
		}
	}
	rid, _ := strconv.ParseUint(fields["route_id"], 10, 32)
	return dns.QueryEvent{
		Timestamp: ts, TookUs: tookUs, ClientIP: fields["client"], DeviceName: fields["device"],
		Domain: domain, Proto: proto, Status: fields["status"], RouteID: uint32(rid),
		ListName: fields["list"], Upstream: fields["upstream"], IPs: ips,
	}, true
}

func parseLogfmtLine(line string) map[string]string {
	out := make(map[string]string, 10)
	for i, n := 0, len(line); i < n; {
		for i < n && line[i] == ' ' {
			i++
		}
		kStart := i
		for i < n && line[i] != '=' && line[i] != ' ' {
			i++
		}
		if i >= n || line[i] != '=' {
			for i < n && line[i] != ' ' {
				i++
			}
			continue
		}
		key := line[kStart:i]
		i++
		if i >= n {
			out[key] = ""
			break
		}
		vStart := i
		if line[i] == '"' {
			for i++; i < n; i++ {
				if line[i] == '\\' && i+1 < n {
					i++
				} else if line[i] == '"' {
					i++
					break
				}
			}
			if u, err := strconv.Unquote(line[vStart:i]); err == nil {
				out[key] = u
			} else {
				out[key] = strings.Trim(line[vStart:i], `"`)
			}
			continue
		}
		for i < n && line[i] != ' ' {
			i++
		}
		out[key] = line[vStart:i]
	}
	return out
}

func (s *Server) buildDNSContext(r *http.Request) DNSInspectorContext {
	ctx := DNSInspectorContext{ClientInAnchor: true}
	if s.broker != nil {
		ctx.Hydrated = s.broker.IsHydratedOnly()
	}
	if s.deps.ConfigMgr != nil && s.deps.ConfigMgr.Get() != nil {
		ctx.AnchorInterface = strings.TrimSpace(s.deps.ConfigMgr.Get().Network.AnchorInterface)
	}
	if r != nil && r.RemoteAddr != "" {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			ctx.ClientRemoteIP = host
		} else {
			ctx.ClientRemoteIP = r.RemoteAddr
		}
	}
	var nets []*net.IPNet
	if ctx.AnchorInterface != "" {
		ctx.AnchorCIDRs, nets = interfaceIPv4Subnets(ctx.AnchorInterface)
	}
	if len(nets) > 0 && ctx.ClientRemoteIP != "" {
		if ip := net.ParseIP(ctx.ClientRemoteIP); ip != nil && !ip.IsLoopback() {
			ctx.ClientInAnchor = ipInSubnets(ip, nets)
		}
	}
	if s.deps.DevTracker == nil {
		return ctx
	}
	snap := s.deps.DevTracker.Snapshot()
	for i := range snap.Devices {
		d := &snap.Devices[i]
		if !d.Active {
			continue
		}
		if len(nets) > 0 {
			if ip := net.ParseIP(d.IP); ip != nil && ipInSubnets(ip, nets) {
				ctx.ActiveClientsOnAnchor++
			}
		} else if ctx.AnchorInterface == "" || d.Interface == "" || strings.EqualFold(d.Interface, ctx.AnchorInterface) {
			ctx.ActiveClientsOnAnchor++
		}
	}
	return ctx
}

func interfaceIPv4Subnets(ifaceName string) ([]string, []*net.IPNet) {
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return nil, nil
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, nil
	}
	var cidrs []string
	var nets []*net.IPNet
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil && !v4.IsLoopback() {
			m := &net.IPNet{IP: v4.Mask(ipNet.Mask), Mask: ipNet.Mask}
			cidrs, nets = append(cidrs, m.String()), append(nets, m)
		}
	}
	return cidrs, nets
}

func ipInSubnets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
