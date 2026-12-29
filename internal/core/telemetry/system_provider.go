// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"bufio"
	"context"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultMeminfoPath = "/proc/meminfo"
	defaultLoadavgPath = "/proc/loadavg"
	defaultUptimePath  = "/proc/uptime"
	defaultStatusPath  = "/proc/self/status"
)

// SystemProvider populates SystemSnapshot from Linux /proc and Go runtime stats.
type SystemProvider struct {
	meminfoPath string
	loadavgPath string
	uptimePath  string
	bootTime    time.Time
}

// NewSystemProvider returns a provider bound to canonical /proc paths.
func NewSystemProvider() *SystemProvider {
	return &SystemProvider{
		meminfoPath: defaultMeminfoPath,
		loadavgPath: defaultLoadavgPath,
		uptimePath:  defaultUptimePath,
		bootTime:    time.Now(),
	}
}

// ID returns the telemetry identifier for this provider.
func (p *SystemProvider) ID() string { return "system" }

// Provide fills the SystemSnapshot fields, degrading gracefully on I/O errors.
func (p *SystemProvider) Provide(_ context.Context, s *Snapshot) {
	if used, free, ok := p.readMemory(); ok {
		s.System.MemoryUsedMB = used
		s.System.MemoryFreeMB = free
	}
	if la, ok := p.readLoadAvg(); ok {
		s.System.LoadAverage = la
	}
	if up, ok := p.readSystemUptime(); ok {
		s.System.SystemUptime = up
	}
	s.System.ProcRSSKB = readProcRSS()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	s.System.GoHeapKB = uint64ToInt(ms.Alloc / 1024)
	s.System.GoSysKB = uint64ToInt(ms.Sys / 1024)
	s.System.Goroutines = runtime.NumGoroutine()
	s.System.CPUCores = runtime.NumCPU()
	s.System.Uptime = time.Since(p.bootTime)
}

func uint64ToInt(v uint64) int {
	if v > math.MaxInt {
		return math.MaxInt
	}
	return int(v)
}

func readProcRSS() int {
	f, err := os.Open(defaultStatusPath)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "VmRSS:") {
			return parseKBLine(line)
		}
	}
	return 0
}

func (p *SystemProvider) readMemory() (usedMB, freeMB int, ok bool) {
	f, err := os.Open(p.meminfoPath)
	if err != nil {
		return 0, 0, false
	}
	defer func() { _ = f.Close() }()

	var totalKB, freeKB, availKB int
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			totalKB = parseKBLine(line)
		case strings.HasPrefix(line, "MemFree:"):
			freeKB = parseKBLine(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			availKB = parseKBLine(line)
		}
	}
	if totalKB == 0 {
		return 0, 0, false
	}

	effectiveFree := availKB
	if effectiveFree == 0 {
		effectiveFree = freeKB
	}
	return (totalKB - effectiveFree) / 1024, effectiveFree / 1024, true
}

func parseKBLine(line string) int {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	n, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0
	}
	return n
}

func (p *SystemProvider) readLoadAvg() ([]float64, bool) {
	data, err := os.ReadFile(p.loadavgPath)
	if err != nil {
		return nil, false
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return nil, false
	}
	out := make([]float64, 3)
	for i := range 3 {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

func (p *SystemProvider) readSystemUptime() (time.Duration, bool) {
	if p.uptimePath == "" {
		return 0, false
	}
	data, err := os.ReadFile(p.uptimePath)
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || secs <= 0 {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}
