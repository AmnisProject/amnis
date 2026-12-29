// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	maxTCPDNSMessage = 4096
	tcpIOTimeout     = 2 * time.Second
)

func (b *AmnisDNSBridge) tcpAcceptLoop(stopCh <-chan struct{}) {
	defer b.wg.Done()

	for {
		select {
		case <-stopCh:
			return
		default:
		}

		b.mu.RLock()
		ln := b.tcpListener
		sem := b.tcpSem
		b.mu.RUnlock()
		if ln == nil {
			return
		}

		_ = ln.SetDeadline(time.Now().Add(1 * time.Second))
		conn, err := ln.AcceptTCP()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			t := time.NewTimer(50 * time.Millisecond)
			select {
			case <-stopCh:
				t.Stop()
				return
			case <-t.C:
			}
			continue
		}

		select {
		case sem <- struct{}{}:
			b.wg.Add(1)
			go func(c *net.TCPConn) {
				defer b.wg.Done()
				defer func() { <-sem }()
				defer func() { _ = c.Close() }()
				b.handleTCPConn(c)
			}(conn)
		default:
			_ = conn.Close()
		}
	}
}

func (b *AmnisDNSBridge) handleTCPConn(client *net.TCPConn) {
	start := time.Now()
	_ = client.SetDeadline(time.Now().Add(tcpIOTimeout))

	query, err := readTCPDNSFrame(client)
	if err != nil {
		return
	}

	snap := b.snapshotSettings()
	info, ok := b.inspectQuery(query, snap.disableIPv6)
	if !ok {
		return
	}
	if len(info.synthResp) > 0 {
		b.recordBlockedAAAA()
		_ = writeTCPDNSFrame(client, info.synthResp)
		return
	}

	resp, usedUpstream, err := b.relayTCP(query, info.domain, info.txID, snap)
	if err != nil {
		b.l.Warn("TCP DNS upstream relay failed",
			slog.String("domain", info.domain),
			slog.Any(logger.KeyError, err))
		return
	}

	clientIP := ""
	if addr, ok := client.RemoteAddr().(*net.TCPAddr); ok {
		clientIP = addr.IP.String()
	}
	status, inject, devName := b.resolveClientDecision(clientIP, info)
	var ips []string
	if inject && len(resp) > 0 {
		ips = b.processResponse(snap.ctx, resp, info.domain, info.routeID)
	}

	_ = writeTCPDNSFrame(client, resp)
	took := time.Since(start)
	b.recordQueryEvent("tcp", clientIP, devName, strings.TrimSuffix(info.domain, "."), status, uint32(info.routeID), info.listName, usedUpstream, snap.upstreamAddr, ips, took)
	b.logProcessedQuery("dns-snoop-tcp", clientIP, devName, info.domain, status, uint32(info.routeID), info.listName, usedUpstream, ips, took)
}

func (b *AmnisDNSBridge) relayTCP(query []byte, domain string, expectedID uint16, snap dnsSettingsSnapshot) (resp []byte, usedUpstream string, err error) {
	if zoneDomain, zoneUp, ok := snap.splitZones.Resolve(domain); ok {
		resp, err := exchangeTCP(zoneUp, query, expectedID)
		return resp, "zone:" + zoneDomain, err
	}
	if snap.builtInDoH && snap.upstreamAddr == defaultLocalUpstream && snap.dohClient != nil {
		ctx := snap.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		if out, label, dohErr := snap.dohClient.Exchange(ctx, query, expectedID); dohErr == nil {
			return out, label, nil
		}
	}
	upstreamAddr := snap.upstreamAddr
	var (
		errResp     []byte
		errUpstream string
	)
	if resp, err := exchangeTCP(upstreamAddr, query, expectedID); err == nil {
		if !isRetryableDNSRCode(resp) {
			return resp, upstreamAddr, nil
		}
		errResp, errUpstream = resp, upstreamAddr
	}
	if upstreamAddr != defaultLocalUpstream {
		if resp, err := exchangeTCP(defaultLocalUpstream, query, expectedID); err == nil {
			if !isRetryableDNSRCode(resp) {
				return resp, defaultLocalUpstream, nil
			}
			if errResp == nil {
				errResp, errUpstream = resp, defaultLocalUpstream
			}
		}
	}
	if snap.allowFallback {
		if resp, err := exchangeTCP(plaintextFallback, query, expectedID); err == nil {
			return resp, plaintextFallback, nil
		}
	}
	if len(errResp) > 0 {
		return errResp, errUpstream, nil
	}
	return nil, "", errors.New("all configured TCP DNS upstreams failed")
}

func exchangeTCP(addr string, query []byte, expectedID uint16) ([]byte, error) {
	conn, err := net.DialTimeout("tcp", addr, fallbackDialTimeout)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(tcpIOTimeout))

	if werr := writeTCPDNSFrame(conn, query); werr != nil {
		return nil, werr
	}
	resp, err := readTCPDNSFrame(conn)
	if err != nil {
		return nil, err
	}
	if len(resp) < 2 || binary.BigEndian.Uint16(resp[:2]) != expectedID {
		return nil, errors.New("dns: tcp upstream transaction ID mismatch")
	}
	return resp, nil
}

func readTCPDNSFrame(r io.Reader) ([]byte, error) {
	var lenBuf [2]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, err
	}
	msgLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	if msgLen == 0 || msgLen > maxTCPDNSMessage {
		return nil, errors.New("dns: invalid tcp frame length")
	}
	buf := make([]byte, msgLen)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func writeTCPDNSFrame(w io.Writer, msg []byte) error {
	n := len(msg)
	if n < 0 || n > maxTCPDNSMessage || n > math.MaxUint16 {
		return errors.New("dns: tcp response exceeds max length")
	}
	frame := make([]byte, 2+n)
	binary.BigEndian.PutUint16(frame[:2], uint16(n))
	copy(frame[2:], msg)
	_, err := w.Write(frame)
	return err
}
