// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

const (
	// DefaultGatewayURL is the local unauthenticated RCI endpoint for Keenetic daemons.
	DefaultGatewayURL = "http://127.0.0.1:79/rci/"
	// DefaultRCITimeout defines the per-attempt HTTP timeout for RCI calls.
	DefaultRCITimeout = 15 * time.Second
	defaultMaxRetries = 3
	defaultRetryDelay = 300 * time.Millisecond
	maxRCIRespBytes   = 4 * 1024 * 1024
)

// Client implements KeeneticClient over local HTTP RCI with retry and NDM error inspection.
type Client struct {
	baseURL    string
	http       *http.Client
	log        *logger.Logger
	maxRetries int
	retryDelay time.Duration
}

// NewClient initializes a new RCI bridge targeting 127.0.0.1:79.
func NewClient(l *logger.Logger) *Client {
	return &Client{
		baseURL:    DefaultGatewayURL,
		http:       &http.Client{Timeout: DefaultRCITimeout},
		log:        l.WithComponent("rci-client"),
		maxRetries: defaultMaxRetries,
		retryDelay: defaultRetryDelay,
	}
}

var execCommandContext = exec.CommandContext

// ExecuteRaw sends a direct NDM command via the local ndmc CLI binary.
func (c *Client) ExecuteRaw(ctx context.Context, command string) (string, error) {
	if strings.ContainsAny(command, "\r\n\x00") {
		return "", errors.New("rci: command contains forbidden control characters")
	}
	out, err := execCommandContext(ctx, "ndmc", "-c", command).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("rci: ndmc failed: %w (output: %s)", err, string(out))
	}
	return string(out), nil
}

// validateNDMToken rejects whitespace, control characters, and shell/CLI separators.
func validateNDMToken(label, value string) error {
	v := strings.TrimSpace(value)
	if v == "" {
		return fmt.Errorf("rci: empty %s", label)
	}
	if strings.ContainsAny(v, " \t\r\n\x00;|&$`\"'\\") {
		return fmt.Errorf("rci: invalid characters in %s: %q", label, value)
	}
	return nil
}

// quoteNDMArg safely double-quotes an NDM CLI argument (e.g. Wi-Fi SSID/password) after rejecting control chars.
func quoteNDMArg(label, value string) (string, error) {
	if value == "" || strings.ContainsAny(value, "\r\n\x00") {
		return "", fmt.Errorf("rci: invalid %s", label)
	}
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, target any) error {
	return c.doWithRetry(ctx, http.MethodGet, endpoint, nil, target)
}

func (c *Client) postJSON(ctx context.Context, endpoint string, payload any) error {
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("rci: marshal failed: %w", err)
		}
	} else {
		body = []byte("{}")
	}
	return c.doWithRetry(ctx, http.MethodPost, endpoint, body, nil)
}

func (c *Client) doWithRetry(ctx context.Context, method, endpoint string, body []byte, target any) error {
	retries := c.maxRetries
	if retries <= 0 {
		retries = 1
	}

	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		respBody, err := c.doAttempt(ctx, method, endpoint, body)
		if err == nil {
			if target != nil && len(bytes.TrimSpace(respBody)) > 0 {
				if decErr := json.Unmarshal(respBody, target); decErr != nil {
					return fmt.Errorf("rci: decode %s failed: %w", endpoint, decErr)
				}
			}
			return nil
		}

		lastErr = err
		if !isRetryable(err) || attempt+1 >= retries {
			return err
		}

		c.log.Warn("rci transient error, retrying",
			slog.String(logger.KeyOp, logger.OpRCIRequest),
			slog.String(logger.KeyPath, endpoint),
			slog.Int(logger.KeyRetry, attempt+1),
			slog.Any(logger.KeyError, err))

		delay := c.retryDelay * time.Duration(attempt+1)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return lastErr
}

func (c *Client) doAttempt(ctx context.Context, method, endpoint string, body []byte) ([]byte, error) {
	fullURL := c.baseURL + strings.TrimPrefix(endpoint, "/")

	var reader io.Reader = http.NoBody
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, reader)
	if err != nil {
		return nil, fmt.Errorf("rci: create request: %w", err)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rci: transport error: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxRCIRespBytes))
	if err != nil {
		return nil, fmt.Errorf("rci: read response: %w", err)
	}

	if resp.StatusCode == http.StatusServiceUnavailable {
		return nil, &httpStatusError{code: resp.StatusCode, body: string(respBody)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("rci: unexpected HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	if err := InspectResponse(respBody); err != nil {
		return nil, err
	}
	return respBody, nil
}

type httpStatusError struct {
	code int
	body string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("rci: HTTP %d: %s", e.code, strings.TrimSpace(e.body))
}

func isRetryable(err error) bool {
	if IsSessionBusy(err) {
		return true
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, io.EOF) {
		return true
	}
	var statusErr *httpStatusError
	return errors.As(err, &statusErr) && statusErr.code == http.StatusServiceUnavailable
}
