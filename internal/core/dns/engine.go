// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/ulm"
	"github.com/AmnisProject/amnis/internal/platform/logger"
	"golang.org/x/net/dns/dnsmessage"
)

const (
	upstreamReadTimeout = 1200 * time.Millisecond
	fallbackDialTimeout = 600 * time.Millisecond
	fallbackReadTimeout = 800 * time.Millisecond
	ipsetInjectTimeout  = 200 * time.Millisecond
	plaintextFallback   = "1.1.1.1:53"
)

type queryInspection struct {
	txID      uint16
	domain    string
	isMatch   bool
	isBypass  bool
	routeID   ulm.RouteID
	listName  string
	synthResp []byte
}

type sourceMatcher interface {
	MatchWithSource(domain string) (ulm.RouteID, string, bool)
}

// handleUDPPacket performs DNS snooping, upstream relay, synchronous IPSet injection, and client reply.
func (b *AmnisDNSBridge) handleUDPPacket(
	conn *net.UDPConn,
	data, respBuf []byte,
	clientAddr *net.UDPAddr,
	upstream **net.UDPConn,
	cachedAddr *string,
) {
	start := time.Now()
	snap := b.snapshotSettings()

	// Loopback guard prevents infinite recursion if NDM misroutes port 53 or our listen port back to us.
	if clientAddr.IP.IsLoopback() && (clientAddr.Port == 53 || clientAddr.Port == snap.listenPort) {
		b.l.Warn("DNS loopback detected, dropping query", slog.String("client", clientAddr.String()))
		return
	}

	info, ok := b.inspectQuery(data, snap.disableIPv6)
	if !ok {
		return
	}
	if len(info.synthResp) > 0 {
		b.recordBlockedAAAA()
		_, _ = conn.WriteToUDP(info.synthResp, clientAddr)
		return
	}

	rn, usedUpstream, err := b.relayUDP(data, respBuf, info.domain, info.txID, snap, upstream, cachedAddr)
	if err != nil {
		b.l.Warn("DNS upstream relay failed",
			slog.String("domain", info.domain),
			slog.Any(logger.KeyError, err))
		return
	}

	clientIP := clientAddr.IP.String()
	status, inject, devName := b.resolveClientDecision(clientIP, info)
	var ips []string
	if inject && rn > 0 {
		ips = b.processResponse(snap.ctx, respBuf[:rn], info.domain, info.routeID)
	}

	_, _ = conn.WriteToUDP(respBuf[:rn], clientAddr)
	took := time.Since(start)
	b.recordQueryEvent("udp", clientIP, devName, strings.TrimSuffix(info.domain, "."), status, uint32(info.routeID), info.listName, usedUpstream, snap.upstreamAddr, ips, took)

	b.qlog.Info("dns query processed",
		slog.String(logger.KeyOp, "dns-snoop"),
		slog.String("client", clientIP),
		slog.String("domain", info.domain),
		slog.String("status", status),
		slog.Duration(logger.KeyTook, took))
}

func (b *AmnisDNSBridge) inspectQuery(data []byte, disableIPv6 bool) (queryInspection, bool) {
	var parser dnsmessage.Parser
	hdr, err := parser.Start(data)
	if err != nil {
		b.l.Debug("failed to parse DNS header", slog.Any(logger.KeyError, err))
		return queryInspection{}, false
	}
	if hdr.Response {
		return queryInspection{}, false
	}

	res := queryInspection{txID: hdr.ID}
	question, qErr := parser.Question()
	if qErr != nil {
		return res, true
	}

	if disableIPv6 && question.Type == dnsmessage.TypeAAAA {
		resp := dnsmessage.Message{
			Header: dnsmessage.Header{
				ID:                 hdr.ID,
				Response:           true,
				RecursionDesired:   hdr.RecursionDesired,
				RecursionAvailable: true,
			},
			Questions: []dnsmessage.Question{question},
		}
		if packed, packErr := resp.Pack(); packErr == nil {
			res.synthResp = packed
		}
		return res, true
	}

	res.domain = question.Name.String()
	if b.ulm != nil {
		if eng := b.ulm.GetActiveEngine(); eng != nil {
			lookup := strings.TrimSuffix(res.domain, ".")
			var (
				routeID ulm.RouteID
				matched bool
			)
			if sm, ok := eng.(sourceMatcher); ok {
				routeID, res.listName, matched = sm.MatchWithSource(lookup)
			} else {
				routeID, matched = eng.Match(lookup)
			}
			if matched {
				if routeID == ulm.RouteBypass {
					res.isBypass = true
				} else {
					res.isMatch = true
					res.routeID = routeID
				}
			}
		}
	}
	return res, true
}

func (b *AmnisDNSBridge) relayUDP(
	data, respBuf []byte,
	domain string,
	expectedID uint16,
	snap dnsSettingsSnapshot,
	cached **net.UDPConn,
	cachedAddr *string,
) (n int, usedUpstream string, err error) {
	// 1. Private Split-DNS zones take strict precedence and never leak to public DoH/WAN.
	if zoneDomain, zoneUp, ok := snap.splitZones.Resolve(domain); ok {
		n, err := dialAndExchangeUDP(zoneUp, data, respBuf, expectedID)
		return n, "zone:" + zoneDomain, err
	}

	// 2. Built-in Go DoH when enabled and no explicit LocalUpstream (e.g. AGH) overrides it.
	if snap.builtInDoH && snap.upstreamAddr == defaultLocalUpstream && snap.dohClient != nil {
		ctx := snap.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if out, label, dohErr := snap.dohClient.Exchange(ctx, data, expectedID); dohErr == nil && len(out) <= len(respBuf) {
			copy(respBuf, out)
			return len(out), label, nil
		}
	}

	upstreamAddr := snap.upstreamAddr
	if *cached != nil && *cachedAddr != upstreamAddr {
		_ = (*cached).Close()
		*cached = nil
		*cachedAddr = ""
	}
	if *cached == nil {
		c, err := net.DialTimeout("udp", upstreamAddr, fallbackDialTimeout)
		if err == nil {
			*cached = c.(*net.UDPConn)
			*cachedAddr = upstreamAddr
		}
	}

	if *cached != nil {
		n, err := exchangeUDP(*cached, data, respBuf, expectedID, upstreamReadTimeout)
		if err == nil {
			return n, upstreamAddr, nil
		}
		// Reset socket on error/timeout so late replies cannot poison subsequent queries.
		_ = (*cached).Close()
		*cached = nil
		*cachedAddr = ""
	}

	// If a custom local upstream (e.g. AdGuard Home) failed, fail over to NDM DoH first.
	if upstreamAddr != defaultLocalUpstream {
		if n, err := dialAndExchangeUDP(defaultLocalUpstream, data, respBuf, expectedID); err == nil {
			return n, defaultLocalUpstream, nil
		}
	}

	if snap.allowFallback {
		n, err := dialAndExchangeUDP(plaintextFallback, data, respBuf, expectedID)
		return n, plaintextFallback, err
	}

	return 0, "", errors.New("all configured DNS upstreams timed out")
}

func dialAndExchangeUDP(addr string, data, respBuf []byte, expectedID uint16) (int, error) {
	conn, err := net.DialTimeout("udp", addr, fallbackDialTimeout)
	if err != nil {
		return 0, err
	}
	defer func() { _ = conn.Close() }()
	return exchangeUDP(conn, data, respBuf, expectedID, fallbackReadTimeout)
}

func exchangeUDP(conn net.Conn, data, respBuf []byte, expectedID uint16, timeout time.Duration) (int, error) {
	deadline := time.Now().Add(timeout)
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write(data); err != nil {
		return 0, err
	}
	for attempt := 0; attempt < 4; attempt++ {
		n, err := conn.Read(respBuf)
		if err != nil {
			return 0, err
		}
		if n >= 2 && binary.BigEndian.Uint16(respBuf[:2]) == expectedID {
			return n, nil
		}
	}
	return 0, errors.New("dns: upstream transaction ID mismatch")
}
