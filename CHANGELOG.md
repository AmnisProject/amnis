# Changelog

All notable changes to **Amnis** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

---

## [1.1.0] - 2026-12-03

Core Resilience & Platform Abstraction release — hardware-validated on **KN-1011** (`mipsle` softfloat, `awg0`) and **KN-1811** (`arm64`, `nwg0`).

### Added
- **Platform Abstraction (`internal/core/platform`)**: Introduced `PlatformPaths` (`KeeneticEntwarePaths()`, `OpenWrtPaths()`), narrow router adapter interfaces (`DNSInterceptor`, `HostDiscovery`, `ServiceLifecycle`, `RouterIdentity`), and an AST guard (`TestNoHardcodedOptPaths`) isolating `/opt/` paths to platform adapters.
- **Site-to-Site RFC1918 Subnet Routing (`AMNIS_S2S`)**: Added `network.site_to_site_subnets`, LAN overlap anti-lockout validation, `amnis route list|add|del`, hot-applied `GET/PUT /api/v1/network/subnets`, and WebUI controls (`SiteToSiteCard.svelte`).
- **Built-in Go DoH Client & Private Split-DNS Zones**: Added a zero-dependency RFC 8484 DoH client (`internal/core/dns/doh.go`, HTTP/2 pool + upstream failover), longest-suffix `SplitZoneRouter` (`internal/core/dns/split_zones.go`, UDP+TCP, zero public DNS leak), `amnis dns doh-builtin|zone`, and hot-applied `/api/v1/dns/config` + WebUI controls.
- **Multi-Tunnel & Relay Auto-Failover**: Added `active_connections[].failover` (`relay_fallback` | `backup_profile` | `both`), anti-flap `FailoverController` with optional `auto_failback`, `amnis vpn failover status|set|on|off|clear`, `GET/PUT /api/v1/vpn/failover`, and WebUI controls (`VpnFailoverCard.svelte`).

### Fixed
- Removed invalid double-hyphen from XML comment in `assets/cli-preview.svg`.
- Resolved build-time npm Dependabot alerts in VitePress documentation dependencies (`docs/package.json` overrides for `vite`, `esbuild`, and `katex`).
- Fixed broken `.sops.yaml` / PR template links, `LICENSE` mismatch (aligned to MIT), and empty-glob handling in `task secrets:verify`.

---

## [1.0.0] - 2026-12-03

Initial public open-source release of **Amnis** for Keenetic routers (MIPSle softfloat `MT7621` and ARM64 `MT7981`/`MT7986`, Linux Kernel 4.9+, Entware).

### Highlights
- **Strict AmneziaWG 3.1+ Mode A Engine**: Dual-path orchestration supporting native KeeneticOS 5.2+ kernel tunnels (`nwg0`), router-owned system tunnels (`SystemProvisioner` with non-destructive lifecycle), and supervised `amneziawg-go` 3.1+ userspace tunnels (`awg0` with UAPI handshake freshness watchdog & self-healer) for KeeneticOS 4.x–5.1. Legacy WireGuard and AWG `< 3.1` are intentionally rejected.
- **Cascade Relay Support**: Non-destructive `Relay { enabled, host, port }` overlay across `nwg0`, `awg0`, and `SystemProvisioner` (with `orig_endpoint` capture and rollback), including automatic import from AmneziaVPN 5.1.1.10+ cascade profiles.
- **Synchronous DNS Micro-Proxy (`:9753`) & ULM 2.0**: UDP+TCP `:53` interception via persistent NDM netfilter hook (`100-amnis-dns`), lazy Radix Tree matching (`MatchWithSource`), `AAAA` suppression, and synchronous `<= 200ms` Netlink `hash:net` IPSet injection (`vishvananda/netlink`). Ships with **13 curated built-in lists** (including `amnis-ru-bypass` at `route_id=0`), custom/external lists (`v2fly`/`dnsmasq`/Clash/GitHub `blob -> raw`, category tags, SSRF-safe preview), and an independent SHA-256 OTA list feed (`/lists`).
- **Multi-Profile Policy-Based Routing (`route_id 1..16`)**: Deterministic mapping to routing tables `100..115`, `CONNMARK 0x64..0x73/0xff`, priorities `90..105`, RFC1918 LAN bypass, optional Split Wi-Fi (`br2`), and VPN-scoped `BlockQUIC` (`AMNIS_QUIC`, `UDP/443`) while keeping Direct WAN on MediaTek PPE/HWNAT hardware offload.
- **Per-Device MAC Policies & FastNAT-Safe VPN Accounting**: RCI `show ip hotspot` LAN client discovery, `AMNIS_DEVICES` (`Split`, `Full VPN`, `Direct Only` via `xt_mac` with IPSet fallback), and `/proc/net/nf_conntrack` VPN RX/TX byte accounting (`ConntrackAccountant` with `AMNIS_ACCT` fallback).
- **Zero-Dependency Native ANSI CLI & Opt-In Embedded WebUI**:
  - Single static Go `1.27.4` binary (`Tailscale Go 1.27.4` on MIPSle softfloat, `~15–19 MB VmRSS`, `< 2 MB` Go heap) with `setup`, `status`, `doctor`, `probe --trace`, `devices`, `vpn`, `ulm`, `dns`, `webui`, `logs`, `update`, `collect`, and reversible `uninstall --full`.
  - Optional embedded Svelte 5 SPA (`//go:embed`, `72 KB` gzip, Dark/Light/Auto, EN + RU, mobile-first) + LAN-only Control API (`br0:9780`, `bcrypt` + CSRF, Live SSE DNS Inspector, 1-click OTA updates), **disabled by default** (`0` open ports / `0` extra RAM) with ANSI QR onboarding.
- **Hardened Supply Chain & Bilingual Documentation**:
  - CI-only releases via `GoReleaser v2` + `Zig CC` + public GHCR builders (`mipsle` softfloat, `arm64`, `amd64`), native Entware `.ipk` packages & `/opkg` feed, fail-closed SHA-256 checksums, SPDX SBOMs, Keyless Sigstore Cosign signatures, and SLSA Build Provenance attestations.
  - Bilingual English & Russian VitePress documentation site ([amnisproject.github.io/amnis](https://amnisproject.github.io/amnis)), including USB and internal-flash Entware setup guides.

[Unreleased]: https://github.com/AmnisProject/amnis/compare/v1.1.0...HEAD
[1.1.0]: https://github.com/AmnisProject/amnis/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/AmnisProject/amnis/releases/tag/v1.0.0
