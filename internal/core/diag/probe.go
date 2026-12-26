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
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/core/ulm"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"
)

// ProbeTraceResult captures a full end-to-end routing trace for a single domain.
type ProbeTraceResult struct {
	LatencyMs   int64    `json:"latency_ms"`
	Domain      string   `json:"domain"`
	ULMMatched  bool     `json:"ulm_matched"`
	ULMAction   string   `json:"ulm_action"` // "unlock" | "bypass" | "direct"
	ListName    string   `json:"list_name,omitempty"`
	RouteID     uint32   `json:"route_id"`
	IPSetName   string   `json:"ipset_name,omitempty"`
	DNSAddr     string   `json:"dns_addr"`
	ResolvedIPs []string `json:"resolved_ips,omitempty"`
	AAAACount   int      `json:"aaaa_count"`
	IPSetHits   []string `json:"ipset_hits,omitempty"`
	DNSError    string   `json:"dns_error,omitempty"`
}

// TraceDomain traces a domain across ULM Radix matching, live DNS micro-proxy resolution,
// and kernel IPSet membership verification.
func TraceDomain(
	ctx context.Context,
	cfg *config.AmnisConfig,
	rawDomain string,
	matchFn func(domain string) (ulm.RouteID, bool),
	listIPSetFn func(ctx context.Context, setName string) ([]string, error),
) ProbeTraceResult {
	start := time.Now()
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(rawDomain), "."))
	dnsAddr := fmt.Sprintf("127.0.0.1:%d", ListenPort(cfg))

	res := ProbeTraceResult{
		Domain:    domain,
		ULMAction: "direct",
		DNSAddr:   dnsAddr,
	}

	if domain == "" {
		res.DNSError = "empty domain"
		return res
	}

	if matchFn != nil {
		if routeID, matched := matchFn(domain); matched {
			res.ULMMatched = true
			if routeID == ulm.RouteBypass {
				res.ULMAction = "bypass"
				res.RouteID = 0
			} else {
				pol := config.ResolveRoutePolicy(uint32(routeID))
				res.ULMAction = "unlock"
				res.RouteID = pol.RouteID
				res.IPSetName = pol.IPSetName
			}
		}
	}

	aIPs, aaaaCount, dnsErr := ProbeLocalDNS(dnsAddr, domain+".")
	res.ResolvedIPs = aIPs
	res.AAAACount = aaaaCount
	if dnsErr != nil {
		res.DNSError = dnsErr.Error()
	}

	if res.IPSetName != "" && len(aIPs) > 0 && listIPSetFn != nil {
		if entries, err := listIPSetFn(ctx, res.IPSetName); err == nil {
			memberSet := make(map[string]struct{}, len(entries))
			for _, e := range entries {
				memberSet[strings.TrimSpace(e)] = struct{}{}
			}
			for _, ip := range aIPs {
				if _, ok := memberSet[ip]; ok {
					res.IPSetHits = append(res.IPSetHits, ip)
				}
			}
		}
	}

	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}

// ProbeLocalDNS queries A and AAAA records through the local Amnis DNS micro-proxy.
func ProbeLocalDNS(addr, domain string) (aIPs []string, aaaaCount int, err error) {
	if !strings.HasSuffix(domain, ".") {
		domain += "."
	}
	aIPs, err = sendDNSQuery(addr, domain, dnsmessage.TypeA)
	if err != nil {
		return nil, 0, err
	}
	aaaaIPs, aaaaErr := sendDNSQuery(addr, domain, dnsmessage.TypeAAAA)
	return aIPs, len(aaaaIPs), aaaaErr
}

func sendDNSQuery(addr, domain string, qtype dnsmessage.Type) ([]string, error) {
	name, err := dnsmessage.NewName(domain)
	if err != nil {
		return nil, err
	}
	q := dnsmessage.Message{
		ID: 0x4242, RecursionDesired: true,
		Questions: []dnsmessage.Question{
			{Name: name, Type: qtype, Class: dnsmessage.ClassINET},
		},
	}
	raw, err := q.Pack()
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("udp", addr, 2*time.Second)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	if _, werr := conn.Write(raw); werr != nil {
		return nil, werr
	}
	buf := make([]byte, 2048)
	n, err := conn.Read(buf)
	if err != nil {
		return nil, err
	}
	var resp dnsmessage.Message
	if uerr := resp.Unpack(buf[:n]); uerr != nil {
		return nil, uerr
	}
	out := make([]string, 0, len(resp.Answers))
	for i := range resp.Answers {
		switch body := resp.Answers[i].Body.(type) {
		case *dnsmessage.AResource:
			out = append(out, net.IP(body.A[:]).String())
		case *dnsmessage.AAAAResource:
			out = append(out, net.IP(body.AAAA[:]).String())
		}
	}
	return out, nil
}

// ProbeTunnelTrace runs a Cloudflare trace over the given tunnel interface using a
// native SO_BINDTODEVICE socket (no external curl binary required on minimal OpenWrt/Entware).
func ProbeTunnelTrace(ctx context.Context, ifaceName string) (string, error) {
	if strings.TrimSpace(ifaceName) == "" {
		return "", errors.New("tunnel interface name is empty")
	}
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	dialer := &net.Dialer{
		Timeout: 4 * time.Second,
		Control: func(_, _ string, c syscall.RawConn) error {
			var bindErr error
			if err := c.Control(func(fd uintptr) {
				bindErr = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, ifaceName)
			}); err != nil {
				return err
			}
			return bindErr
		},
	}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: 4 * time.Second,
		DisableKeepAlives:   true,
	}
	defer transport.CloseIdleConnections()

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "https://1.1.1.1/cdn-cgi/trace", http.NoBody)
	if err != nil {
		return "", err
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("trace HTTP %d", resp.StatusCode)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return "", err
	}

	var ipStr, locStr, coloStr string
	for line := range strings.SplitSeq(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "ip="):
			ipStr = strings.TrimPrefix(line, "ip=")
		case strings.HasPrefix(line, "loc="):
			locStr = strings.TrimPrefix(line, "loc=")
		case strings.HasPrefix(line, "colo="):
			coloStr = strings.TrimPrefix(line, "colo=")
		}
	}
	if ipStr == "" {
		return "", errors.New("empty trace response")
	}
	return fmt.Sprintf("exit_ip=%s · loc=%s · colo=%s (via %s)", ipStr, locStr, coloStr, ifaceName), nil
}
