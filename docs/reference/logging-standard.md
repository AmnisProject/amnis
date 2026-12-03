---
description: "Logfmt-only slog standard, split rotating log files, canonical keys in constants.go, and AST meta-test enforcement."
---

# Amnis Logging Standard: Logfmt-Only Observability

## 1. Core Mandate: Logfmt Only (`slog.NewTextHandler`)

All operational logging in Amnis MUST use Go's `log/slog` with **`slog.NewTextHandler`** (logfmt `key=value` format). **`slog.NewJSONHandler` is strictly prohibited** in production code paths.

Rationale on embedded MIPS/ARM routers:
- **Zero-Overhead Rendering**: Logfmt avoids JSON escaping/allocation overhead on 128 MB MIPS32 cores.
- **Direct SSH Readability**: Operators and `amnis service logs` inspect `/opt/var/log/amnis.log` and `/opt/var/log/amnis-queries.log` directly without `jq` or external parsers.
- **Deterministic Tooling**: `amnis collect`, `amnis status`, and `cmd/amnis-testbench` consume logfmt natively.

### Static Messages, Typed Attributes

- **Message**: MUST be a static string literal (no `fmt.Sprintf`).
- **Attributes**: Pass dynamic values with typed helpers (`slog.String`, `slog.Int`, `slog.Duration`, `slog.Any`).

```go
// Prohibited
l.Info(fmt.Sprintf("fetching %s", url))

// Mandatory
l.Info("fetching remote resource", slog.String(logger.KeyURL, url))
```

---

## 2. Split Rotating Log Architecture (`internal/platform/logger/`)

To prevent high-frequency DNS snooping events from drowning critical daemon/VPN/RCI diagnostics or exhausting router tmpfs/flash storage, Amnis splits logs across two dedicated outputs backed by a mutex-guarded **`RotatingWriter`** (capped at `DefaultMaxLogBytes = 2 MB`, keeping at most one `.1` backup):

| Stream | Path | Component Routing | CLI Inspection |
| :--- | :--- | :--- | :--- |
| **System Operational Log** | `/opt/var/log/amnis.log` | All components except `dns-query` | `amnis service logs` |
| **DNS Query Snoop Log** | `/opt/var/log/amnis-queries.log` | `component=dns-query` (`logger.ComponentDNSQuery`) | `amnis service logs --queries` |
| **Resource Heartbeat** | `/opt/var/log/amnis.log` | `op=monitor` / resource telemetry lines | `amnis service logs --resources` |

### Key Implementation Guarantees

- **Interactive CLI Isolation (`logger.NewTUI`)**: Suppresses console stdout logging during interactive `amnis setup` / `amnis status` while continuing to record structured events to the rotating log file if `--log-file` is set.
- **Non-Interactive Split Routing (`logger.NewWithQueryFile`)**: Routes `component=dns-query` exclusively to the query file writer so system logs stay clean.
- **Cryptographic Trace Correlation (`logger.WithTrace`)**: Generates a 24-character hex trace ID using `crypto/rand` (stored under a dedicated private `traceCtxKey` distinct from `loggerCtxKey`) and propagates it across `context.Context`.
- **Safe `RotatingWriter`**: Rejects nil/empty paths safely without panicking and rotates atomically via rename when the file size reaches 2 MB.
- **No Shell Redirection Bypass**: `S96amnis` passes `--log-file /opt/var/log/amnis.log` directly to `amnis start` instead of shell `>> $LOG_FILE`, ensuring all writes pass through `RotatingWriter`.

---

## 3. Canonical Keys & Operations (`internal/platform/logger/constants.go`)

All canonical attribute keys (`Key*`) and operation names (`Op*`) are defined in a single source of truth: [`internal/platform/logger/constants.go`](https://github.com/AmnisProject/amnis/blob/main/internal/platform/logger/constants.go).

Core reserved keys include:
- `component`, `op`, `trace_id`, `stage`, `scope`, `service`
- `error`, `reason`, `status`, `action`, `mode`
- `iface`, `bridge`, `ip`, `ips`, `dst`, `port`, `endpoint`, `url`, `path`
- `mark`, `table`, `ipset`, `set`, `rule_count`
- `domain`, `client`, `upstream`, `provider`, `profile`, `entries`, `count`, `bytes`
- `took`, `latency`, `retry`, `pid`, `uptime`, `version`, `model`, `arch`, `os`
- `vm_rss_kb`, `go_heap_kb`, `goroutines`, `load_avg`, `vpn_active`, `dns_queries`

---

## 4. Log Levels

- **`DEBUG`**: Detailed RCI payloads, individual iptables/Netlink steps, parser traces. Disabled by default (`--debug`).
- **`INFO`**: Lifecycle milestones (`daemon starting`, `tunnel provisioned`, `ulm sync completed`, `resource heartbeat`). Default production level.
- **`WARN`**: Recoverable anomalies (upstream DNS timeout with failover, self-healed PBR table drift, stale cache fallback).
- **`ERROR`**: Actionable failures (RCI unreachable, UAPI `errno != 0`, invalid AWG 3.1+ profile, Netlink failure).

---

## 5. Automated AST Enforcement (`internal/meta/logging_test.go`)

The meta-test suite runs on every `task test` and CI build, loading canonical keys directly from `internal/platform/logger/constants.go` via Go's AST parser:

1. **No JSON Logging**: Fails if `slog.NewJSONHandler` appears in any non-test `.go` file.
2. **No Raw Printf/Stdlib Log**: Prohibits `fmt.Print*`, `log.Print*`, and `println` in business logic packages (explicitly allow-listed for CLI/TUI presentation files).
3. **Canonical Key Validation**: Checks `slog.*` and `*Context` logging calls (correctly skipping the `ctx` argument) against `constants.go` when `AMNIS_STRICT_KEYS=1` is enabled.
4. **Parse Error Fail-Closed**: Fails the build if any Go source file fails AST parsing.
5. **No Secret Leakage**: Never log `PrivateKey`, `PresharedKey`, `HeaderProtectionKey`, router passwords, or WPA2 passphrases.

---

## See Also

- [Engineering Standards](engineering-standards.md)
- [CLI & Configuration Reference](cli-and-config-spec.md)
