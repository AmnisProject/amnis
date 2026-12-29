// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package dns

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/AmnisProject/amnis/internal/core/config"
)

const (
	dohContentType     = "application/dns-message"
	dohAttemptTimeout  = 2500 * time.Millisecond
	dohDialTimeout     = 1500 * time.Millisecond
	dohMaxResponseSize = 4096
)

type dohEndpoint struct {
	name string
	url  string
}

// DoHClient is a zero-dependency RFC 8484 DNS-over-HTTPS client backed by stdlib net/http.
// It uses HTTP/2 connection pooling and prefers bootstrap IP URLs (1.1.1.1, 8.8.8.8, 9.9.9.9)
// so DNS resolution never depends on an external plaintext resolver.
type DoHClient struct {
	mu             sync.RWMutex
	endpoints      []dohEndpoint
	preferred      int
	httpCli        *http.Client
	allowLocalTest bool
}

// NewDoHClient constructs a DoHClient for the given trusted upstream servers.
// Pass a custom httpClient in tests (e.g. httptest.NewTLSServer().Client()); nil uses a tuned HTTP/2 pool.
func NewDoHClient(upstreams []config.DoHServer, httpClient *http.Client) *DoHClient {
	allowLocal := httpClient != nil
	cli := httpClient
	if cli == nil {
		cli = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				Proxy: nil,
				DialContext: (&net.Dialer{
					Timeout:   dohDialTimeout,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
				},
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          8,
				MaxIdleConnsPerHost:   4,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   dohDialTimeout,
				ExpectContinueTimeout: 500 * time.Millisecond,
			},
		}
	}
	c := &DoHClient{httpCli: cli, allowLocalTest: allowLocal}
	c.SetUpstreams(upstreams)
	return c
}

func isDisallowedDoHHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	return false
}

// isRetryableDNSRCode reports whether a wire DNS response carries SERVFAIL (2) or REFUSED (5).
func isRetryableDNSRCode(pkt []byte) bool {
	if len(pkt) < 4 {
		return false
	}
	rcode := pkt[3] & 0x0f
	return rcode == 2 || rcode == 5
}

// SetUpstreams replaces the configured DoH endpoints atomically.
func (c *DoHClient) SetUpstreams(upstreams []config.DoHServer) {
	if len(upstreams) == 0 {
		upstreams = config.DefaultDoHUpstreams()
	}
	eps := make([]dohEndpoint, 0, len(upstreams))
	for _, u := range upstreams {
		raw := strings.TrimSpace(u.URL)
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			continue
		}
		if !c.allowLocalTest && isDisallowedDoHHost(parsed.Hostname()) {
			continue
		}
		name := strings.TrimSpace(u.Name)
		if name == "" {
			name = parsed.Hostname()
		}
		eps = append(eps, dohEndpoint{name: name, url: raw})
	}
	c.mu.Lock()
	c.endpoints = eps
	c.preferred = 0
	c.mu.Unlock()
}

// Exchange sends a wire-format DNS query over RFC 8484 POST and fails over across configured upstreams.
func (c *DoHClient) Exchange(ctx context.Context, query []byte, expectedID uint16) (resp []byte, label string, err error) {
	if c == nil {
		return nil, "", errors.New("doh: nil client")
	}
	c.mu.RLock()
	eps := c.endpoints
	startIdx := c.preferred
	cli := c.httpCli
	c.mu.RUnlock()

	if len(eps) == 0 {
		return nil, "", errors.New("doh: no valid https upstreams configured")
	}
	if startIdx < 0 || startIdx >= len(eps) {
		startIdx = 0
	}

	var (
		lastErr       error
		fallbackResp  []byte
		fallbackLabel string
	)
	for i := range eps {
		idx := (startIdx + i) % len(eps)
		ep := eps[idx]
		out, exErr := exchangeDoHOnce(ctx, cli, ep.url, query, expectedID)
		if exErr == nil {
			if isRetryableDNSRCode(out) {
				if fallbackResp == nil {
					fallbackResp = out
					fallbackLabel = "doh:" + ep.name
				}
				lastErr = fmt.Errorf("%s: dns rcode %d", ep.name, out[3]&0x0f)
				continue
			}
			if idx != startIdx {
				c.mu.Lock()
				if idx < len(c.endpoints) {
					c.preferred = idx
				}
				c.mu.Unlock()
			}
			return out, "doh:" + ep.name, nil
		}
		lastErr = fmt.Errorf("%s: %w", ep.name, exErr)
	}
	if fallbackResp != nil {
		return fallbackResp, fallbackLabel, nil
	}
	return nil, "", fmt.Errorf("doh: all upstreams failed: %w", lastErr)
}

func exchangeDoHOnce(ctx context.Context, cli *http.Client, endpointURL string, query []byte, expectedID uint16) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, dohAttemptTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpointURL, bytes.NewReader(query))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", dohContentType)
	req.Header.Set("Accept", dohContentType)

	res, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 512))
		return nil, fmt.Errorf("http status %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, dohMaxResponseSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) < 2 || len(body) > dohMaxResponseSize {
		return nil, fmt.Errorf("invalid dns payload size %d", len(body))
	}
	if binary.BigEndian.Uint16(body[:2]) != expectedID {
		return nil, errors.New("transaction ID mismatch")
	}
	return body, nil
}

// SetBuiltInDoH toggles the built-in Go DoH resolver and hot-updates its upstream list.
func (b *AmnisDNSBridge) SetBuiltInDoH(enabled bool, upstreams []config.DoHServer) {
	b.mu.Lock()
	b.builtInDoH = enabled
	if enabled {
		if b.dohClient == nil {
			b.dohClient = NewDoHClient(upstreams, nil)
		} else if upstreams != nil {
			b.dohClient.SetUpstreams(upstreams)
		}
	}
	b.mu.Unlock()
}

// SetDoHClient injects a custom DoHClient (primarily for hermetic TLS unit tests).
func (b *AmnisDNSBridge) SetDoHClient(cli *DoHClient) {
	b.mu.Lock()
	b.dohClient = cli
	b.mu.Unlock()
}
