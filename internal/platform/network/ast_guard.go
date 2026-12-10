// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// MaxStreamSize caps streamed ULM downloads/files at 20 MB to protect router RAM.
const MaxStreamSize int64 = 20 * 1024 * 1024

// ErrStreamTooLarge is returned when a streamed list exceeds MaxStreamSize.
var ErrStreamTooLarge = errors.New("ast: stream exceeds 20MB safety limit")

// AstGuard (Amnis Secure Transport Guard) is the unified entry point for all external data.
type AstGuard struct {
	log          *logger.Logger
	policy       *TrustPolicy
	downloader   *Downloader
	streamClient *http.Client
}

// NewAstGuard initializes the secure transport layer.
func NewAstGuard(l *logger.Logger, p *TrustPolicy) *AstGuard {
	return &AstGuard{
		log:          l.WithComponent("ast-guard"),
		policy:       p,
		downloader:   NewDownloader(l, p),
		streamClient: newPolicyHTTPClient(60*time.Second, p),
	}
}

// FetchConfig retrieves configuration data into memory with a strict 1 MB limit.
func (g *AstGuard) FetchConfig(ctx context.Context, source string) ([]byte, error) {
	start := time.Now()
	g.log.Debug("fetching configuration data",
		slog.String(logger.KeyOp, logger.OpFetchConfig),
		slog.String(logger.KeyURL, redactSource(source)))

	data, err := g.fetchRaw(ctx, source, int64(config.MaxConfigSize))
	if err != nil {
		return nil, err
	}

	g.log.Info("fetch config complete",
		slog.String(logger.KeyOp, logger.OpFetchConfig),
		slog.Int(logger.KeyBytes, len(data)),
		slog.Duration(logger.KeyTook, time.Since(start)))

	return data, nil
}

// FetchStream provides a bounded streaming reader (<= 20 MB) for ULM lists.
func (g *AstGuard) FetchStream(ctx context.Context, source string) (io.ReadCloser, error) {
	start := time.Now()
	g.log.Debug("initiating data stream",
		slog.String(logger.KeyOp, logger.OpFetchStream),
		slog.String(logger.KeyURL, redactSource(source)))

	var (
		stream io.ReadCloser
		err    error
	)

	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		stream, err = g.fetchRemoteStream(ctx, source)
	} else {
		stream, err = g.fetchLocalStream(source)
	}

	if err != nil {
		g.log.Error("stream initiation failed",
			slog.String(logger.KeyOp, logger.OpFetchStream),
			slog.Any(logger.KeyError, err))
		return nil, err
	}

	g.log.Info("data stream active",
		slog.String(logger.KeyOp, logger.OpFetchStream),
		slog.Duration(logger.KeyTook, time.Since(start)))

	return &boundedReadCloser{rc: stream, remaining: MaxStreamSize}, nil
}

func (g *AstGuard) fetchRaw(ctx context.Context, source string, limit int64) ([]byte, error) {
	source = strings.TrimSpace(source)

	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return g.downloader.Fetch(ctx, source)
	}

	if isInlineConfigPayload(source) {
		if int64(len(source)) > limit {
			return nil, config.ErrConfigTooLarge
		}
		return []byte(source), nil
	}

	if strings.Contains(source, "/") || strings.HasPrefix(source, ".") {
		return g.readBoundedLocalFile(source, limit)
	}

	if int64(len(source)) > limit {
		return nil, config.ErrConfigTooLarge
	}
	return []byte(source), nil
}

func (g *AstGuard) readBoundedLocalFile(path string, limit int64) ([]byte, error) {
	if err := g.policy.ValidatePath(path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("ast: file open failed: %w", err)
	}
	defer func() {
		_ = f.Close()
	}()

	if info, statErr := f.Stat(); statErr == nil && info.Size() > limit {
		return nil, config.ErrConfigTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("ast: file read failed: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, config.ErrConfigTooLarge
	}
	return data, nil
}

func isInlineConfigPayload(s string) bool {
	return strings.HasPrefix(s, "vpn://") ||
		strings.Contains(s, "[Interface]") ||
		strings.HasPrefix(s, "{") ||
		strings.Contains(s, "\n") ||
		strings.Contains(s, "=")
}

// redactSource prevents inline VPN configs containing private keys from ever entering logs.
func redactSource(source string) string {
	trimmed := strings.TrimSpace(source)
	if isInlineConfigPayload(trimmed) {
		return "<inline-redacted>"
	}
	return trimmed
}

func (g *AstGuard) fetchRemoteStream(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if valErr := g.policy.ValidateURL(u); valErr != nil {
		return nil, valErr
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Amnis/3.1 (Keenetic; MIPS/ARM64)")

	resp, err := g.streamClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("ast: remote error %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (g *AstGuard) fetchLocalStream(path string) (io.ReadCloser, error) {
	if err := g.policy.ValidatePath(path); err != nil {
		return nil, err
	}
	return os.Open(path)
}

type boundedReadCloser struct {
	rc        io.ReadCloser
	remaining int64
}

func (b *boundedReadCloser) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.rc.Read(probe[:])
		if n > 0 {
			return 0, ErrStreamTooLarge
		}
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.rc.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func (b *boundedReadCloser) Close() error {
	return b.rc.Close()
}
