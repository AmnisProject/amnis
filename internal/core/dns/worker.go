// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// worker processes incoming UDP DNS requests synchronously using a persistent upstream socket.
func (b *AmnisDNSBridge) worker(id int, stopCh <-chan struct{}) {
	defer b.wg.Done()

	b.l.Debug("dns worker started",
		slog.String(logger.KeyOp, logger.OpBootstrap),
		slog.Int("id", id))

	var upstream *net.UDPConn
	var upstreamAddr string
	defer func() {
		if upstream != nil {
			_ = upstream.Close()
		}
	}()

	buf := make([]byte, 2048)
	respBuf := make([]byte, dohMaxResponseSize)

	for {
		select {
		case <-stopCh:
			b.l.Debug("dns worker stopping", slog.Int("id", id))
			return
		default:
		}

		b.mu.RLock()
		conn := b.conn
		b.mu.RUnlock()
		if conn == nil {
			return
		}

		// No shared SetReadDeadline here: Stop() closes the UDP socket to unblock all workers
		// cleanly without racing deadlines across concurrent readers.
		n, clientAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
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

		b.handleUDPPacket(conn, buf[:n], respBuf, clientAddr, &upstream, &upstreamAddr)
	}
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
	for range 4 {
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
