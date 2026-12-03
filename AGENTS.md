# AGENTS.md — Amnis Engineering Charter

> Canonical architectural invariants and contribution rules for **Amnis** (for both human contributors and automated coding tools).

## Project Overview

| Key | Value |
|-----|-------|
| **Domain** | Policy-based VPN routing & DNS micro-proxy daemon for Keenetic embedded routers |
| **Tech Stack** | Go 1.27.4, Tailscale Go 1.27.4 (MIPSle), Native ANSI CLI, Opt-in Embedded Svelte 5 SPA (`72 KB gzip`) |
| **Target Platform** | MIPSle softfloat (MT7621) + ARM64 (MT7622/MT7981/MT7986), Linux Kernel 4.9, Entware (`/opt`) |
| **Architecture** | Clean Architecture (`internal/core` vs `internal/platform`), UDP+TCP DNS Snooping (`:9753`) + Netlink `hash:net` IPSet (`amnis_unlock[_N]`) + Multi-profile `CONNMARK 0x64..0x73/0xff` PBR (`table 100..115`, `priority 90..105`) + Per-Device MAC Policies (`AMNIS_DEVICES`, FastNAT-safe `ConntrackAccountant` + `AMNIS_ACCT` fallback) + VPN-scoped `BlockQUIC` (`AMNIS_QUIC`) + RCI (`127.0.0.1:79`) |
| **Secrets Standard** | **SOPS + age** (`secrets/*.sops.*`, `.sops.yaml`) for local hardware testbench configs. Plaintext credentials in Git are strictly forbidden |
| **License** | MIT |

## Architectural & Platform Invariants

1. **Strict AmneziaWG 3.1+ Mandate**: Legacy WireGuard and AmneziaWG `< 3.1` (`1.0`, `1.5`, `2.0`) are strictly rejected across the project due to active and passive TSPU DPI fingerprinting vulnerabilities (static magic headers, predictable handshake lengths, and cookie probing). Amnis exclusively targets **AmneziaWG 3.1+ Mode A** (`HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`, dynamic timers, and CPS `I1`–`I5`).
2. **NO HARD-FLOAT (MIPSle)**: `GOARCH=mipsle GOMIPS=softfloat` is the ONLY allowed target for MIPS builds.
3. **64-Bit Atomic Alignment**: All 64-bit atomic fields (`atomic.Int64`, `atomic.Uint64`) MUST be placed as the **first field** in their struct (8-byte aligned) to prevent `SIGBUS` panics on 32-bit MIPS. Enforced by `TestMIPSAtomicAlignment` in `internal/meta/architecture_test.go`.
4. **MIPS Toolchain**: Production MIPS releases MUST be compiled with **Tailscale Go 1.27.4** (`tailscale_go` build tag, `ghcr.io/amnisproject/mips-builder:latest`), which includes critical Kernel 4.9 futex and memory-pressure patches.
5. **CI-Only Release Builds**: Manual local cross-compilation (`GOARCH=mipsle go build`) is prohibited for production releases or hardware validation. Trusted artifacts are produced exclusively by CI/CD (`GoReleaser v2` + `Zig CC`).
6. **Logfmt-Only Logging**: Operational logs MUST use `slog.NewTextHandler` (logfmt) with canonical keys from `internal/platform/logger/constants.go`. `slog.NewJSONHandler` is prohibited in production code paths. System logs (`/opt/var/log/amnis.log`) and high-frequency DNS snooping logs (`/opt/var/log/amnis-queries.log`, `component=dns-query`) are strictly separated and capped by a 2 MB `RotatingWriter`.
7. **Clean Architecture & Granularity**: `internal/core/*` MUST NOT import `internal/platform/rci`, `internal/platform/netstack`, or `internal/platform/tui`. Production code MUST NOT contain test mocks (`internal/testutil/` only). Keep `.go` source files modular (target `< 200` lines, hard ceiling `250` lines). No `//nolint` without explicit inline justification.
8. **Zero Plaintext Secrets**: Never commit real VPN private keys, preshared keys, router credentials, or private endpoint IPs in unit test fixtures (`pkg/parsers/testdata/` uses synthetic RFC 5737 addresses and `dGVzdC1...` dummy keys).

## Documentation Index

- [Documentation Hub](docs/index.md) — Complete Diátaxis index.
- [Architecture Overview](docs/explanation/amnis-architecture.md) — Clean Architecture, DNS micro-proxy (`:9753`), Netlink `hash:net` IPSet, Per-Device Policies, and Keenetic RCI integration.
- [Ironclad PBR Orchestration](docs/explanation/ironclad-pbr-orchestration.md) — `CONNMARK 0x64..0x73/0xff`, routing tables `100..115`, priorities `90..105`, and RFC1918 LAN bypass.
- [CLI & Configuration Reference](docs/reference/cli-and-config-spec.md) — Subcommands, `amnis.json` schema, canonical constants, and runtime hooks.
- [Keenetic RCI Specification](docs/reference/keenetic-rci-ultimate-spec.md) — KeeneticOS 4.x / 5.x HTTP RCI (`127.0.0.1:79`) endpoints and DNS/IPv6 hardening.
- [Hardware Validation Pipeline](docs/how-to/hardware-validation-pipeline.md) — End-to-end SSH testbench procedure for KN-1011 (MIPSle) and KN-1811 (ARM64).
- [Development Pipeline](docs/how-to/amnis-development-pipeline.md) — Local workflow, `Taskfile.yml`, `lefthook`, and CI/CD architecture.
- [Roadmap](docs/roadmap.md) — Milestone history and upcoming releases.

## Quality Gates

Before proposing any commit or Pull Request, verify all checks pass via [Taskfile.yml](Taskfile.yml):

```bash
task lint            # golangci-lint v2
task test            # go test -race ./... (includes internal/meta AST guards)
task web:build       # svelte-check + Vite 6 embedded SPA build
task lists:lint      # ULM 2.0 catalog & CIDR validation
task docs:build      # VitePress documentation build
task secrets:verify  # gitleaks + SOPS encryption verification
govulncheck ./...    # Go 1.27.4 stdlib + dependency CVE scan
```
