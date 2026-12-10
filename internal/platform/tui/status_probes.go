// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package tui

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

func detectActiveTunnelIface() string {
	for _, cand := range []string{"awg0", "nwg0", "nwg1", "wg0"} {
		if _, err := net.InterfaceByName(cand); err == nil {
			return cand
		}
	}
	return "awg0"
}

func readInterfaceIPv4(iface *net.Interface) string {
	addrs, err := iface.Addrs()
	if err != nil {
		return "no-ip"
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
			return a.String()
		}
	}
	return "no-ipv4"
}

func readSysNetStat(iface, metric string) uint64 {
	b, err := os.ReadFile(fmt.Sprintf("/sys/class/net/%s/statistics/%s", iface, metric))
	if err != nil {
		return 0
	}
	v, _ := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	return v
}

func readAWGUserspaceUAPI(iface string) (endpoint, hsAge string, rx, tx uint64) {
	conn, err := net.DialTimeout("unix", "/var/run/amneziawg/"+iface+".sock", 300*time.Millisecond)
	if err != nil {
		return "", "", 0, 0
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	_, _ = conn.Write([]byte("get=1\n\n"))

	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			break
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "endpoint":
			endpoint = v
		case "rx_bytes":
			rx, _ = strconv.ParseUint(v, 10, 64)
		case "tx_bytes":
			tx, _ = strconv.ParseUint(v, 10, 64)
		case "last_handshake_time_sec":
			if sec, err := strconv.ParseInt(v, 10, 64); err == nil && sec > 0 {
				hsAge = time.Since(time.Unix(sec, 0)).Round(time.Second).String()
			}
		}
	}
	return endpoint, hsAge, rx, tx
}

func readProcVmRSS(pid string) string {
	if pid == "" {
		return ""
	}
	b, err := os.ReadFile("/proc/" + pid + "/status")
	if err != nil {
		return ""
	}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(ln, "VmRSS:") {
			return strings.TrimSpace(strings.TrimPrefix(ln, "VmRSS:"))
		}
	}
	return ""
}

func readLoadAvg() string {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return ""
	}
	f := strings.Fields(string(b))
	if len(f) >= 3 {
		return fmt.Sprintf("%s %s %s", f[0], f[1], f[2])
	}
	return ""
}

func readUptime() string {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return ""
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return ""
	}
	sec, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return ""
	}
	return (time.Duration(sec) * time.Second).Round(time.Minute).String()
}

// readTailLines reads up to the last 64 KB of path using Seek to avoid full-file allocations on MIPS.
func readTailLines(path string, n int) []string {
	if n <= 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()

	const maxTailBytes = 64 * 1024
	if info, statErr := f.Stat(); statErr == nil && info.Size() > maxTailBytes {
		_, _ = f.Seek(-maxTailBytes, io.SeekEnd)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxTailBytes+1))
	if err != nil {
		return nil
	}
	raw := strings.TrimSpace(string(b))
	if raw == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

func formatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	suffixes := []string{"KB", "MB", "GB", "TB"}
	return fmt.Sprintf("%.1f %s", float64(b)/float64(div), suffixes[exp])
}
