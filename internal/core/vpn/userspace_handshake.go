// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package vpn

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHandshakeMaxStale     = 4 * time.Minute
	defaultHandshakeStartupGrace = 3 * time.Minute
)

// ErrStaleHandshake indicates that the AmneziaWG peer handshake has expired
// or failed to establish within the startup grace window.
var ErrStaleHandshake = errors.New("vpn-uapi: tunnel handshake is stale")

type uapiPeerStatus struct {
	LastHandshakeSec int64
	RxBytes          uint64
	TxBytes          uint64
	KeepaliveSec     int
	Endpoint         string
}

func queryUAPIStatus(ctx context.Context, sockPath string) (uapiPeerStatus, error) {
	conn, err := dialUAPISocket(ctx, sockPath, 1)
	if err != nil {
		return uapiPeerStatus{}, err
	}
	defer func() { _ = conn.Close() }()

	_ = conn.SetDeadline(time.Now().Add(uapiIOTimeout))
	if _, err := io.WriteString(conn, "get=1\n\n"); err != nil {
		return uapiPeerStatus{}, fmt.Errorf("vpn-uapi: write failed: %w", err)
	}

	var (
		st    uapiPeerStatus
		errno string
	)
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			break
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "errno":
			errno = val
		case "last_handshake_time_sec":
			if parsed, perr := strconv.ParseInt(val, 10, 64); perr == nil && parsed > st.LastHandshakeSec {
				st.LastHandshakeSec = parsed
			}
		case "rx_bytes":
			if parsed, perr := strconv.ParseUint(val, 10, 64); perr == nil {
				st.RxBytes += parsed
			}
		case "tx_bytes":
			if parsed, perr := strconv.ParseUint(val, 10, 64); perr == nil {
				st.TxBytes += parsed
			}
		case "persistent_keepalive_interval":
			loStr, _, _ := strings.Cut(val, "-")
			if parsed, perr := strconv.Atoi(strings.TrimSpace(loStr)); perr == nil {
				st.KeepaliveSec = parsed
			}
		case "endpoint":
			st.Endpoint = val
		}
	}
	if err := scanner.Err(); err != nil {
		return uapiPeerStatus{}, fmt.Errorf("vpn-uapi: read response failed: %w", err)
	}
	if errno != "0" {
		return uapiPeerStatus{}, fmt.Errorf("vpn-uapi: daemon returned errno=%q", errno)
	}
	return st, nil
}

func evaluateHandshakeFreshness(
	st uapiPeerStatus,
	startedAt, now time.Time,
	maxStale, startupGrace time.Duration,
) error {
	if st.LastHandshakeSec > 0 {
		age := now.Sub(time.Unix(st.LastHandshakeSec, 0))
		if age < 0 {
			return nil
		}
		if age > maxStale {
			return fmt.Errorf("%w: last handshake %s ago (rx=%d tx=%d)",
				ErrStaleHandshake, age.Round(time.Second), st.RxBytes, st.TxBytes)
		}
		return nil
	}

	if startedAt.IsZero() {
		return nil
	}
	if sinceStart := now.Sub(startedAt); sinceStart > startupGrace {
		return fmt.Errorf("%w: no handshake established %s after start (rx=%d tx=%d)",
			ErrStaleHandshake, sinceStart.Round(time.Second), st.RxBytes, st.TxBytes)
	}
	return nil
}
