// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package telemetry

import (
	"context"
	"time"
)

// ServiceStatus represents the current lifecycle state of a managed component.
type ServiceStatus string

const (
	// StatusInactive indicates the service is initialized but not running.
	StatusInactive ServiceStatus = "inactive"
	// StatusStarting indicates the service is currently in its bootstrap phase.
	StatusStarting ServiceStatus = "starting"
	// StatusRunning indicates the service is fully operational.
	StatusRunning ServiceStatus = "running"
	// StatusDegraded indicates the service is running with errors or limited capacity.
	StatusDegraded ServiceStatus = "degraded"
	// StatusCrashed indicates the service encountered a fatal error.
	StatusCrashed ServiceStatus = "crashed"
	// StatusRestarting indicates the supervisor is attempting to recover the service.
	StatusRestarting ServiceStatus = "restarting"
	// StatusPaused indicates traffic interception is suspended.
	StatusPaused ServiceStatus = "paused"
)

// Snapshot represents a consistent point-in-time view of the Amnis daemon.
// All 64-bit fields are placed first in their respective structs for 8-byte MIPS32 alignment.
type Snapshot struct {
	Timestamp    time.Time       `json:"timestamp"`
	Network      NetworkSnapshot `json:"network"`
	Services     ServiceSnapshot `json:"services"`
	Intelligence IntelSnapshot   `json:"intelligence"`
	DNS          DNSSnapshot     `json:"dns"`
	System       SystemSnapshot  `json:"system"`
}

// NetworkSnapshot tracks VPN tunnel health and byte counters.
type NetworkSnapshot struct {
	// 64-bit fields kept first for 8-byte alignment on MIPS32.
	VPNHandshakeAge time.Duration `json:"vpn_handshake_age_ns,omitempty"`
	VPNRxBytes      uint64        `json:"vpn_rx_bytes"`
	VPNTxBytes      uint64        `json:"vpn_tx_bytes"`
	VPNRx24hBytes   uint64        `json:"vpn_rx_24h_bytes"`
	VPNTx24hBytes   uint64        `json:"vpn_tx_24h_bytes"`

	VPNActive   bool   `json:"vpn_active"`
	VPNProtocol string `json:"vpn_protocol"`
	VPNEndpoint string `json:"vpn_endpoint"`
	VPNIface    string `json:"vpn_iface,omitempty"`
}

// DNSUpstreamStat captures per-upstream query volume and average latency.
type DNSUpstreamStat struct {
	Target       string  `json:"target"`
	Role         string  `json:"role"`
	Queries      uint64  `json:"queries"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
}

// DNSClientStat captures 24-hour rolling query volume for a single LAN client.
type DNSClientStat struct {
	ClientIP   string `json:"client_ip"`
	DeviceName string `json:"device_name,omitempty"`
	Queries    uint64 `json:"queries"`
	Hits       uint64 `json:"hits"`
}

// DNSSnapshot tracks cumulative DNS micro-proxy counters, average latency, and upstream breakdown.
type DNSSnapshot struct {
	QueriesTotal   uint64            `json:"queries_total"`
	HitsTotal      uint64            `json:"hits_total"`
	BypassTotal    uint64            `json:"bypass_total"`
	DirectDevTotal uint64            `json:"direct_dev_total"`
	BlockedAAAA    uint64            `json:"blocked_aaaa"`
	QPS            float64           `json:"qps"`
	AvgLatencyMs   float64           `json:"avg_latency_ms"`
	Upstreams      []DNSUpstreamStat `json:"upstreams,omitempty"`
	TopClients     []DNSClientStat   `json:"top_clients,omitempty"`
}

// ServiceSnapshot tracks the health of managed payloads.
type ServiceSnapshot struct {
	GlobalStatus ServiceStatus            `json:"global_status"`
	Workers      map[string]ServiceStatus `json:"workers"`
}

// IntelSnapshot tracks kernel IPSet metrics.
type IntelSnapshot struct {
	IPSetCount int `json:"ipset_count"`
}

// SystemSnapshot provides router and Amnis daemon process metrics.
type SystemSnapshot struct {
	// 64-bit fields kept first for 8-byte alignment on MIPS32.
	Uptime       time.Duration `json:"uptime"`
	SystemUptime time.Duration `json:"system_uptime,omitempty"`

	MemoryUsedMB int       `json:"memory_used_mb"`
	MemoryFreeMB int       `json:"memory_free_mb"`
	ProcRSSKB    int       `json:"proc_rss_kb"`
	GoHeapKB     int       `json:"go_heap_kb"`
	GoSysKB      int       `json:"go_sys_kb"`
	Goroutines   int       `json:"goroutines"`
	CPUCores     int       `json:"cpu_cores,omitempty"`
	LoadAverage  []float64 `json:"load_average"`
}

// Provider is the contract implemented by telemetry data sources feeding the Hub.
type Provider interface {
	ID() string
	Provide(ctx context.Context, s *Snapshot)
}
