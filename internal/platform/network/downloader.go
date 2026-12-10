// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package network

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const maxRedirects = 5

// Downloader provides secure HTTPS retrieval with redirect validation and strict size limits.
type Downloader struct {
	client *http.Client
	log    *logger.Logger
	policy *TrustPolicy
}

// NewDownloader initializes a downloader enforcing TrustPolicy on both initial URL and redirects.
func NewDownloader(l *logger.Logger, policy *TrustPolicy) *Downloader {
	return &Downloader{
		client: newPolicyHTTPClient(15*time.Second, policy),
		log:    l.WithComponent("network.downloader"),
		policy: policy,
	}
}

// NewSafeHTTPClient builds an HTTP client enforcing TrustPolicy on redirects and resolved dial IPs.
func NewSafeHTTPClient(timeout time.Duration, policy *TrustPolicy) *http.Client {
	return newPolicyHTTPClient(timeout, policy)
}

func newPolicyHTTPClient(timeout time.Duration, policy *TrustPolicy) *http.Client {
	transport := &http.Transport{
		Proxy:               nil,
		DialContext:         policy.SafeDialContext(&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}),
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        8,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("security: too many redirects")
			}
			if policy == nil {
				return ErrUntrustedDomain
			}
			if err := policy.ValidateURL(req.URL); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}

// Fetch retrieves remote content enforcing MaxConfigSize (1 MB) and TrustPolicy.
func (d *Downloader) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	d.log.Debug("fetching remote resource",
		slog.String(logger.KeyOp, logger.OpFetchConfig),
		slog.String(logger.KeyURL, rawURL))

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("downloader: invalid URL: %w", err)
	}

	if d.policy == nil {
		return nil, ErrUntrustedDomain
	}
	if err = d.policy.ValidateURL(u); err != nil {
		d.log.Error("security policy violation",
			slog.String(logger.KeyOp, logger.OpFetchConfig),
			slog.String(logger.KeyURL, rawURL),
			slog.Any(logger.KeyError, err))
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("downloader: create request: %w", err)
	}
	req.Header.Set("User-Agent", "Amnis/3.1 (Keenetic; MIPS/ARM64)")

	resp, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloader: request failed: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloader: unexpected status code: %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, config.MaxConfigSize+1))
	if err != nil {
		return nil, fmt.Errorf("downloader: read body: %w", err)
	}

	if len(data) > config.MaxConfigSize {
		d.log.Error("resource exceeds size limit",
			slog.String(logger.KeyOp, logger.OpFetchConfig),
			slog.String(logger.KeyURL, rawURL),
			slog.Int(logger.KeyBytes, len(data)))
		return nil, config.ErrConfigTooLarge
	}

	d.log.Info("remote resource fetched",
		slog.String(logger.KeyOp, logger.OpFetchConfig),
		slog.String(logger.KeyURL, rawURL),
		slog.Int(logger.KeyBytes, len(data)))

	return data, nil
}
