// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package rci

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func init() {
	execCommandContext = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		if name == "ndmc" && len(args) > 1 && args[1] == "show version" {
			return exec.CommandContext(ctx, "sh", "-c", `printf "map[version:5.1.5]"`)
		}
		return exec.CommandContext(ctx, "sh", "-c", `exit 0`)
	}
	writeProcSys = func(_, _ string) error { return nil }
}

func newTestClient(baseURL string) *Client {
	c := NewClient(logger.NewDiscard())
	c.baseURL = baseURL + "/"
	c.retryDelay = time.Millisecond
	return c
}

func TestClient_ExecuteRaw(t *testing.T) {
	t.Parallel()
	client := newTestClient("http://127.0.0.1:1")

	resp, err := client.ExecuteRaw(context.Background(), "show version")
	if err != nil {
		t.Fatalf("ExecuteRaw failed: %v", err)
	}
	if resp != "map[version:5.1.5]" {
		t.Errorf("got %q, want map[version:5.1.5]", resp)
	}

	if _, err := client.ExecuteRaw(context.Background(), "show version\nrm -rf /"); err == nil {
		t.Error("expected control-char injection to be rejected")
	}
}

func TestClient_RetryOnSessionBusyAnd503(t *testing.T) {
	t.Parallel()

	t.Run("SessionBusy200OK", func(t *testing.T) {
		t.Parallel()
		attempts := 0
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			attempts++
			if attempts == 1 {
				_, _ = w.Write([]byte(`{"error":{"code":"1","message":"session busy"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"model":"KN-1011","release":"5.01.C.5"}`))
		}))
		defer ts.Close()

		c := newTestClient(ts.URL)
		ver, err := c.GetVersion(context.Background())
		if err != nil {
			t.Fatalf("GetVersion failed after retry: %v", err)
		}
		if attempts != 2 || ver.Model != "KN-1011" {
			t.Errorf("attempts=%d model=%q", attempts, ver.Model)
		}
	})

	t.Run("HTTP503Retry", func(t *testing.T) {
		t.Parallel()
		attempts := 0
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			attempts++
			if attempts == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"model":"KN-1811"}`))
		}))
		defer ts.Close()

		c := newTestClient(ts.URL)
		ver, err := c.GetVersion(context.Background())
		if err != nil {
			t.Fatalf("GetVersion failed after 503 retry: %v", err)
		}
		if attempts != 2 || ver.Model != "KN-1811" {
			t.Errorf("attempts=%d model=%q", attempts, ver.Model)
		}
	})
}

func TestClient_Inspects200OKErrorsAndValidatesTokens(t *testing.T) {
	t.Parallel()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"error","message":"invalid argument"}`))
	}))
	defer ts.Close()

	c := newTestClient(ts.URL)
	if _, err := c.GetVersion(context.Background()); err == nil {
		t.Fatal("expected HTTP 200 NDM error to be surfaced")
	}

	if err := c.MuteInterfaceDNS(context.Background(), "Bridge0; reboot"); err == nil {
		t.Fatal("expected injection in iface token to be rejected")
	}
	if err := c.ConfigureDoH(context.Background(), []string{"https://dns.google;id"}); err == nil {
		t.Fatal("expected injection in DoH URL to be rejected")
	}
	if got, err := quoteNDMArg("ssid", `My "Home" WiFi`); err != nil || !strings.HasPrefix(got, `"`) {
		t.Fatalf("quoteNDMArg failed: got=%q err=%v", got, err)
	}
}

func TestClient_RequestErrors(t *testing.T) {
	t.Parallel()

	t.Run("StatusError", func(t *testing.T) {
		t.Parallel()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer ts.Close()

		c := newTestClient(ts.URL)
		if err := c.getJSON(context.Background(), "show/version", nil); err == nil {
			t.Error("expected status error, got nil")
		}
	})

	t.Run("DecodeError", func(t *testing.T) {
		t.Parallel()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{invalid json`))
		}))
		defer ts.Close()

		c := newTestClient(ts.URL)
		var target struct{}
		if err := c.getJSON(context.Background(), "show/version", &target); err == nil {
			t.Error("expected decode error, got nil")
		}
	})

	t.Run("RetryableTransientTransportErrors", func(t *testing.T) {
		t.Parallel()
		if !isRetryable(fmt.Errorf("dial tcp: %w", syscall.ECONNREFUSED)) {
			t.Error("expected ECONNREFUSED to be retryable")
		}
		if !isRetryable(fmt.Errorf("read: %w", io.EOF)) {
			t.Error("expected io.EOF to be retryable")
		}
	})
}
