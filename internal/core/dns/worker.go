// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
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

		_ = conn.SetReadDeadline(time.Now().Add(1 * time.Second))
		n, clientAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}

		b.handleUDPPacket(conn, buf[:n], respBuf, clientAddr, &upstream, &upstreamAddr)
	}
}
