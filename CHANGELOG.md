# Changelog

All notable changes to **Amnis** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.2.3] - 2026-12-20

Security maintenance release upgrading Go & Tailscale Go to `1.27.5`, patching stdlib and `golang.org/x/net` CVEs, hardening Dependabot configuration, and refreshing Svelte 5 WebUI dependencies.

### Security
- **Go `1.27.5` & Tailscale Go `1.27.5` Toolchain Upgrade**: Upgraded `go.mod`, CI/release workflows, and GHCR Docker builders (`cross-builder`, `mips-builder` via `tailscale.go1.27` = `go1.27.5`) to resolve 4 Go standard library vulnerabilities (`GO-2026-7052`, `GO-2026-7051`, `GO-2026-7049`, `GO-2026-7038`).
- **Go Dependencies (`go.mod`, `go.sum`)**: Upgraded `golang.org/x/net` (`v0.63.0` -> `v0.65.0`, resolving reachable `GO-2026-7051` in ULM domain IDNA normalization and `GO-2026-7052`), `golang.org/x/crypto` (`v0.59.0` -> `v0.62.0`), `golang.org/x/sys` (`v0.50.0` -> `v0.51.0`), and `golang.org/x/text` (`v0.44.0` -> `v0.45.0`).

### Changed
- **WebUI (`web/`)**: Updated `svelte` (`5.59.2` -> `5.62.0`) and `svelte-check` (`4.7.9` -> `4.8.1`), migrating deprecated `{@const ...}` tags to Svelte 5.62 declaration tags (`{const ... = $derived(...)}`) in `DnsInspector.svelte`, `Lists.svelte`, and `Vpn.svelte` (`0 errors, 0 warnings`, `75.1 KB` gzip).
- **CI / Dependabot (`.github/dependabot.yml`)**: Scoped `/web` and `/docs` grouped updates to `minor`/`patch` and ignored uncoordinated major jumps for `vite`, `@sveltejs/vite-plugin-svelte`, `typescript`, and `mermaid` to prevent broken `npm ERESOLVE` PRs.

---

## [1.2.2] - 2026-12-11

Security Hardening, Subsystem Remediation & GNU AGPL-3.0-only Code Fixation release — validated live on **KN-1811 Ultra** (`arm64`, KeeneticOS `5.2`) and across **OpenWrt `23.05.5`, `24.10.8`, and `25.12.6`** (`128 MB RAM` PVE lab, 30/30 stages).

### Security
- **Control API & ULM (`internal/platform/api/`, `internal/platform/network/`)**: Restricted `PUT /api/v1/ulm/providers` to catalog-verified entries and preserved server-managed URLs; locked all `user-*` list read/write/delete operations to a validated `safeUserListPath` inside `userListsDir()` (blocking arbitrary file read/write/delete). Aligned `ext-*` lists and `/api/v1/ulm/lists/preview` onto the unified `TrustPolicy` allowlist with SSRF-safe `SafeDialContext` (blocking DNS rebinding to `127.0.0.1:79`/RFC1918/CGNAT) and redirect validation. Narrowed `TrustPolicy.AllowedPaths` and added ancestor-walk `EvalSymlinks`.
- **OTA Updater (`internal/platform/updater/`, `handlers_update.go`)**: Enforced strict SemVer regex validation on `version` (blocking URL path injection and local path traversal), prevented API version downgrades, blocked HTTPS-to-HTTP redirects, capped tar/gzip decompression at 64 MiB, rejected duplicate binaries, and fixed `os.Rename` backup error handling and SemVer 2.0 prerelease comparison.
- **Auth, Setup & Perimeter (`internal/platform/api/`, `web/`)**: Restricted `/api/v1/setup/*` strictly to setup sessions (preventing operational sessions from bypassing `current_password`), made `ClaimSetupToken` immediately single-use with URL token stripping (`history.replaceState`), added LAN `Host` header validation against DNS rebinding, revoked active SSE streams on logout/password change, fixed expired-cookie `setup_required` detection, and added rate limiting to password changes.
- **Stateful Firewall, UAPI, RCI & Diagnostics**: Gated inbound VPN forwarding on `ct state established,related` (OpenWrt) and `-m conntrack --ctstate RELATED,ESTABLISHED` (Keenetic) so unsolicited inbound VPN traffic cannot reach LAN hosts. Validated `I1`–`I5` CPS templates and enforced `HeaderProtectionKey` in `BuildUAPIConfig`. Hardened `ApplySystemRelay`/`OrigEndpoint` and `IsValidUserspaceIface` (`awg0..awg99`). Expanded `diag/collect` secret redaction (`private_key=`, `vpn://`, `Bearer`, env tokens) and added a 4 MiB output cap.

### Fixed
- **Failover & Supervisor (`internal/core/vpn/`, `internal/core/supervisor/`)**: Fixed unreachable default VPN failover (`FailThreshold = 3` vs `probeRecoveryThreshold = 2`) by preserving failure counts across startup grace until a real handshake is observed (`HasLiveHandshake`); allowed `performProbe` to recover `StatusCrashed` tunnels; forwarded `ReconcilePBR` on `FailoverController`; skipped `control-api` in `handleDrift`; serialized lifecycle ops with `opMu` and awaited background loops on `Stop()`. Preserved `Failover` on `PUT /api/v1/vpn/active` and wired `FailoverState` into Control API on both Keenetic and OpenWrt.
- **Keenetic & OpenWrt Data Plane**: Introduced `AMNIS_FORWARD` on Keenetic so `AMNIS_QUIC` (`BlockQUIC`) and `AMNIS_ACCT` are never shadowed by tunnel `ACCEPT` rules, and applied `filter`/`mangle` tables + active `VPNIface` on `InstallNDMHook`/`pause`/`resume`; removed destructive global `Teardown`/`Cleanup` from `NativeProvisioner.PreStart` and per-tunnel `Stop`; kept WebUI reachable in `PAUSED` mode; resolved WebUI Setup Wizard `EADDRINUSE` deadlock; installed DNS DNAT hooks after `orchestrator.Start()` to eliminate startup DNS blackholes; switched OpenWrt telemetry to `NewNFTSetProvider`; added `config.Manager.ReloadIfModified()` so `amnis devices set` persists across maintenance ticks; fixed `InferSystemTunnelIface` so userspace `awg*.conf` profiles are not stored as literal interface names; synchronized `opkg`/`apk` package metadata during OpenWrt `amnis uninstall`; fixed `scripts/install-openwrt.sh` `DISTRIB_ARCH` detection for `mipsel_24kc` routers and prerequisite ordering (`ca-bundle`/`curl`).
- **DNS, ULM, RCI & WebUI**: Fixed `b.ctx` data race, UDP upstream redial on hot-reload, 4096B UDP DoH buffer, and non-public A-record IPSet filtering; blocked bare TLD (`.com`) Radix Tree poisoning, private/`< /8` L3 CIDRs, premature `commit()` before `StatusSuspicious`, silent 20 MB truncation, and unvalidated OTA feed paths/content; fixed RCI status-array error inspection, `vpn://` `json.Number` / IPv6 endpoints, WebUI restart 401 storm, and hermetic offline unit tests (`cmd/amnis-wrt` `24.3s → 1.06s`).

### Changed
- **GNU AGPL-3.0-only Code Fixation**: Embedded REUSE/SPDX `SPDX-License-Identifier: AGPL-3.0-only` headers across all 373+ source files enforced by `TestAGPLLicenseFixation`; added AGPL-3.0 §13 license & Corresponding Source notices to WebUI (`App.svelte`, `Login.svelte`, `Diagnostics.svelte`, `embed.go`) and Control API (`/api/v1/auth/me`, `/api/v1/system/info`); added license/source line to CLI `version`; bundled `LICENSE` in all GoReleaser `.tar.gz` archives (§4/§6); added `"license": "AGPL-3.0-only"` to `web/package.json`/`docs/package.json` and OCI labels to Dockerfiles.

---

## [1.2.1] - 2026-12-09

### Changed
- Relicensed project from `MIT` to **GNU Affero General Public License v3.0 (`AGPL-3.0-only`)** across `LICENSE`, Entware/OpenWrt `.ipk` package metadata (`scripts/build-ipk.sh`, `scripts/build-openwrt-ipk.sh`), `README.md`, `README.ru.md`, `CONTRIBUTING.md`, `AGENTS.md`, and VitePress documentation footers.
- Updated `golang.org/x/net` to `v0.63.0` and refreshed GitHub Actions workflow versions.

---

## [1.2.0] - 2026-12-04

Multi-Platform OpenWrt (`fw4` / `nftables`) Target, Monorepo CLI Consolidation & Unified Platform-Aware WebUI release — validated on **KN-1811 Ultra** (`arm64`, KeeneticOS `5.2`) and across **OpenWrt `23.05.5`, `24.10.8`, and `25.12.6`** (`128 MB RAM` PVE lab).

### Added
- **Native OpenWrt 23.05 / 24.10 / 25.12+ Target (`cmd/amnis-wrt`, `internal/platform/openwrt/`)**:
  - Isolated atomic `table inet amnis` (`nft -f -`, zero new Go dependencies) with `flags interval; auto-merge;` sets, `fw4` forward include + `flow_offloading=1` coexistence, 8-bit `ct mark` / `meta mark` preservation (`mwan3`/`sqm` safe), `route_localnet=1` + `dnat ip to 127.0.0.1:9753` anti-blackhole DNS interception, `output` chain for Site-to-Site Split-DNS, native `ether saddr` per-device MAC policies, `procd` init service (`amnis.init`), and LAN-only `ubus`/DHCP leases/ARP host discovery.
  - Multi-arch GoReleaser v2 pipeline (`.goreleaser.openwrt.yaml`, `amd64` / `arm64` / `armv7` / `mipsle` softfloat with bundled `amneziawg-go` 3.1+ Mode A, SPDX SBOM, Keyless Cosign, SLSA provenance), native OpenWrt `.ipk` builder (`scripts/build-openwrt-ipk.sh`), and POSIX installer (`scripts/install-openwrt.sh` supporting both `opkg` and `apk`).
  - Reproducible multi-version PVE validation runbook (`docs/how-to/openwrt-pve-validation-lab.md`) and architectural decision record (`docs/adr/0001-openwrt-monorepo-target.md`).
- **Unified Platform-Aware WebUI & Control API (`web/`, `internal/platform/api/`)**:
  - Decoupled Control API via `api.PlatformController` with `platform`, `supports_split_wifi`, and `default_bridge` capabilities; the single embedded Svelte 5 SPA (`75.8 KB gzip`) now adapts natively between Keenetic (`br0`, Split Wi-Fi, Native/Userspace AWG) and OpenWrt (`br-lan`, Userspace AWG 3.1+).
- **Monorepo CLI & TermUI Consolidation (`internal/cli/`, `internal/platform/termui/`)**:
  - Extracted vendor-neutral ANSI/QR/TTY (`termui`) and shared CLI/daemon handlers (`internal/cli`), achieving **88.1%** shared production Go code in `cmd/amnis-wrt` (`>90%` including WebUI) with strict transitive compile-time isolation (`TestPlatformIsolation`).
  - Added configurable OTA `ArchivePrefix` / `ChecksumName` (`amnis-wrt` + `checksums-openwrt.txt`) and `GOARCH=arm` (`armv7`) support in `internal/platform/updater/`.
  - Added pure-Go `SO_BINDTODEVICE` egress probe in `amnis doctor` stage 5 (removing `curl` runtime dependency on minimal routers).

### Fixed
- Aligned `KeeneticEntwarePaths().PIDFile` with `S96amnis` (`/var/run/amnis.pid`) so `amnis doctor` and `amnis status` consistently track the RAM tmpfs PID file on Keenetic routers.
- Resolved `Entry.ResolvedLocalPath()` in ULM 2.0 catalog and `AstGuard` sandbox paths to honor the active platform's `ConfigDir` (`/etc/amnis` vs `/opt/etc/amnis`).
- Installed `curl` prerequisite in `scripts/install-openwrt.sh` to avoid stock `uclient-fetch` timeouts on long GitHub Releases `302` redirects.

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

[Unreleased]: https://github.com/AmnisProject/amnis/compare/v1.2.0...HEAD
[1.2.0]: https://github.com/AmnisProject/amnis/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/AmnisProject/amnis/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/AmnisProject/amnis/releases/tag/v1.0.0
