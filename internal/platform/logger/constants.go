// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package logger

// Component names with special routing behavior.
const (
	ComponentDNSQuery = "dns-query"
)

// Ironclad Logging Dictionary — canonical operation names for the "op" key.
const (
	// Platform Ops
	OpBootstrap   = "bootstrap"
	OpCleanup     = "cleanup"
	OpProbe       = "probe"
	OpNetlinkSync = "netlink-sync"
	OpPBRApply    = "pbr-apply"
	OpPBRCleanup  = "pbr-cleanup"
	OpIPSetCreate = "ipset-create"
	OpIPSetFlush  = "ipset-flush"

	// RCI / Keenetic Ops
	OpRCIRequest   = "rci-request"
	OpRCIBatch     = "rci-batch"
	OpRCIInterface = "rci-interface"
	OpRCIDNS       = "rci-dns"
	OpRCISave      = "rci-save"

	// Core / Business Ops
	OpStoreAdd    = "store-add"
	OpStoreGet    = "store-get"
	OpStoreList   = "store-list"
	OpStoreDelete = "store-delete"
	OpFetchConfig = "fetch-config"
	OpFetchStream = "fetch-stream"
	OpProvision   = "provision"
	OpTeardown    = "teardown"
	OpHealthCheck = "health-check"
	OpStateChange = "state-change"
	OpMonitor     = "monitor"
	OpCollect     = "collect"
	OpReconcile   = "reconcile"
)

// Canonical structured logging keys enforced by internal/meta/logging_test.go.
const (
	KeyComponent      = "component"
	KeyOp             = "op"
	KeyTook           = "took"
	KeyIface          = "iface"
	KeyURL            = "url"
	KeyBytes          = "bytes"
	KeyRetry          = "retry"
	KeyError          = "error"
	KeyMark           = "mark"
	KeyTable          = "table"
	KeyService        = "service"
	KeyTraceID        = "trace_id"
	KeyStage          = "stage"
	KeyScope          = "scope"
	KeyPayload        = "payload"
	KeyRuleCount      = "rule_count"
	KeyIPSet          = "ipset"
	KeyCollectArchive = "collect_archive"
	KeyCommand        = "command"
	KeyMode           = "mode"
	KeyPath           = "path"
	KeyFull           = "full"
	KeyPort           = "port"
	KeySet            = "set"
	KeyCount          = "count"
	KeyEnabled        = "enabled"
	KeyName           = "name"
	KeyBridge         = "bridge"
	KeyDst            = "dst"
	KeyModel          = "model"
	KeyArch           = "arch"
	KeyOS             = "os"
	KeyDomain         = "domain"
	KeyClient         = "client"
	KeyEndpoint       = "endpoint"
	KeyStatus         = "status"
	KeyVersion        = "version"
	KeyProfile        = "profile"
	KeyPID            = "pid"
	KeyReason         = "reason"
	KeyProvider       = "provider"
	KeyEntries        = "entries"
	KeyAction         = "action"
	KeyIP             = "ip"
	KeyIPs            = "ips"
	KeyList           = "list"
	KeyDevice         = "device"
	KeyRouteID        = "route_id"
	KeyLatency        = "latency"
	KeyUpstream       = "upstream"
	KeyUptime         = "uptime"
	KeyRSSKB          = "vm_rss_kb"
	KeyHeapKB         = "go_heap_kb"
	KeyGoroutines     = "goroutines"
	KeyLoadAvg        = "load_avg"
	KeyVPNActive      = "vpn_active"
	KeyDNSQueries     = "dns_queries"
)
