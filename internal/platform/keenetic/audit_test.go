// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package keenetic

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AmnisProject/amnis/internal/platform/logger"
	"github.com/AmnisProject/amnis/internal/platform/rci"
	"github.com/AmnisProject/amnis/internal/testutil/rcitest"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	if len(args) == 0 {
		os.Exit(1)
	}

	switch args[0] {
	case "ip":
		if strings.Contains(strings.Join(args, " "), "br0") {
			fmt.Printf("inet 192.168.1.1/24 scope global br0 UP\n")
			os.Exit(0)
		}
		os.Exit(1)
	case "iptables-save":
		fmt.Printf("# Empty NAT table\n")
		os.Exit(0)
	}
	os.Exit(0)
}

func TestHelperProcessExhausted(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	os.Exit(1)
}

func mockExecHelper(helperName string) func(context.Context, string, ...string) *exec.Cmd {
	return func(ctx context.Context, command string, args ...string) *exec.Cmd {
		cs := append([]string{"-test.run=" + helperName, "--", command}, args...)
		cmd := exec.CommandContext(ctx, os.Args[0], cs...)
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
		return cmd
	}
}

func TestRunAudit_Success(t *testing.T) {
	oldExec := execCommand
	execCommand = mockExecHelper("TestHelperProcess")
	t.Cleanup(func() { execCommand = oldExec })

	client := rcitest.NewMockClient()
	client.GetVersionFunc = func(_ context.Context) (*rci.ShowVersionResponse, error) {
		return &rci.ShowVersionResponse{
			Release: "5.2.0",
			NDW:     rci.VersionFeatures{Components: "dns-https, dns-tls"},
		}, nil
	}

	report, err := RunAudit(context.Background(), client)
	if err != nil {
		t.Fatalf("RunAudit failed: %v", err)
	}
	if report.SelectedBridge != "Bridge0" || report.SelectedBridgeID != 0 {
		t.Errorf("expected Bridge0 (0), got %s (%d)", report.SelectedBridge, report.SelectedBridgeID)
	}
	if !report.Components.HasDOH || !report.Components.HasDOT {
		t.Error("expected DOH and DOT detected")
	}
	if report.Components.AWGMode != "native-3.1" || !report.Components.AWGReady {
		t.Errorf("expected native-3.1 ready, got %+v", report.Components)
	}
}

func TestRunAudit_RCIFailure(t *testing.T) {
	oldExec := execCommand
	execCommand = mockExecHelper("TestHelperProcess")
	t.Cleanup(func() { execCommand = oldExec })

	client := rcitest.NewMockClient()
	client.GetVersionFunc = func(_ context.Context) (*rci.ShowVersionResponse, error) {
		return nil, errors.New("RCI connection refused")
	}

	if _, err := RunAudit(context.Background(), client); err == nil {
		t.Fatal("expected error on RCI failure")
	}
}

func TestRunAudit_NoBridgeAvailable(t *testing.T) {
	oldExec := execCommand
	execCommand = mockExecHelper("TestHelperProcessExhausted")
	t.Cleanup(func() { execCommand = oldExec })

	client := rcitest.NewMockClient()
	if _, err := RunAudit(context.Background(), client); err == nil {
		t.Fatal("expected error when no bridge is available")
	}
}

func TestIsNativeAWG31Supported(t *testing.T) {
	t.Parallel()
	cases := []struct {
		ver  string
		want bool
	}{
		{"5.2.0", true},
		{"5.2.10", true},
		{"5.10.0", true},
		{"6.0.1", true},
		{"5.1.9", false},
		{"4.3.6", false},
		{"10.0.0", true},
		{"", false},
		{"invalid", false},
	}
	for _, tc := range cases {
		if got := IsNativeAWG31Supported(tc.ver, ""); got != tc.want {
			t.Errorf("IsNativeAWG31Supported(%q) = %v, want %v", tc.ver, got, tc.want)
		}
	}
}

func TestHasBinaryMarker_StreamingBoundary(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "fakebin")
	const prefixLen = 32*1024 - 5
	marker := []byte("header_protection_key")
	buf := make([]byte, prefixLen+len(marker)+4096)
	copy(buf[prefixLen:], marker)
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatalf("write fakebin: %v", err)
	}
	found, err := HasBinaryMarker(path, []byte("header_protection_key"))
	if err != nil || !found {
		t.Errorf("expected marker across 32KB chunk boundary, got found=%v err=%v", found, err)
	}
	found, err = HasBinaryMarker(path, []byte("nonexistent_marker"))
	if err != nil || found {
		t.Errorf("unexpected detection of nonexistent marker: found=%v err=%v", found, err)
	}
}

func TestCheckPortAvailable(t *testing.T) {
	t.Parallel()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind udp: %v", err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port

	if err := CheckPortAvailable(port); err == nil {
		t.Errorf("expected busy port %d to return error", port)
	}
	_ = conn.Close()

	if err := CheckPortAvailable(port); err != nil {
		t.Errorf("expected released port %d to be available, got %v", port, err)
	}
}

func TestAuditComponents_NilLoggerSafe(t *testing.T) {
	t.Parallel()
	client := rcitest.NewMockClient()
	client.GetVersionFunc = func(_ context.Context) (*rci.ShowVersionResponse, error) {
		return &rci.ShowVersionResponse{Release: "5.2.1", NDW: rci.VersionFeatures{Components: "dns-https"}}, nil
	}
	rep := &AuditReport{}
	if err := auditComponents(context.Background(), client, rep, logger.NewDiscard()); err != nil {
		t.Fatalf("auditComponents failed: %v", err)
	}
	if !rep.Components.HasDOH {
		t.Error("expected HasDOH=true")
	}
}
