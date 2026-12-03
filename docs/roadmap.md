---
description: "Concise milestone history and upcoming roadmap for Amnis."
---

# Amnis Project Roadmap

## Completed Milestones

### Phase 1–2: Foundation, RCI & Netlink Data Plane
- Established Clean Architecture (`internal/core/` vs `internal/platform/`) and triple-track CI/CD (`amd64`, `arm64`, `mipsle` softfloat).
- Migrated from fragile `ndmc` CLI wrappers to direct HTTP RCI (`127.0.0.1:79`) with polymorphic JSON decoding (`internal/platform/rci/flex`).
- Verified Linux Kernel 4.9 compatibility on MIPS32r2 and ARM64 (`CONNMARK` + PBR Table `100` + Tailscale Go MIPS stabilization).

### Phase 3–3.6: Standalone Core, ULM & Production Persistence
- Built the Unlock List Manager (`ULM`) Radix Tree (`O(k)` domain matching) and direct Netlink `amnis_unlock` (`hash:net`) IPSet engine.
- Replaced brittle `:53` / `opkg dns-override` interception with the persistent NDM netfilter hook (`/opt/etc/ndm/netfilter.d/100-amnis-dns` -> `127.0.0.1:9753`).
- Introduced Entware daemonization (`S96amnis`), atomic configuration persistence (`fsync` + rename + `.bak`), and `amnis pause/resume/uninstall`.

### Phase 4–4.4 (`v0.42.5` – `v0.49.1`): AmneziaWG 3.1+ Mode A, Native CLI & Hardware Validation
- **Strict AmneziaWG 3.1+ Mode A Mandate**: Permanently retired legacy WireGuard, AWG `< 3.1`, Xray/VLESS/Shadowsocks, `sing-box`, and `SmartDNS`.
- **Dual-Path Tunnel Orchestration**: Native KeeneticOS 5.2+ RCI `.wireguard.asc` (`nwg0`) and Userspace `amneziawg-go` 3.1+ UAPI (`awg0`) for KeeneticOS 4.x–5.1.
- **Zero-Dependency Native ANSI CLI**: Replaced `bubbletea`/`lipgloss` with native ANSI CLI (`amnis setup`, `amnis status`), lowering MIPSle Go heap usage to `< 1 MB`.
- **Split Wi-Fi & Router Hardening**: Added automated Split Wi-Fi (`br2`) provisioning, RFC1918 LAN bypass, default IPv6 lockdown, ISP DNS stripping, and DoH enforcement.
- **Field-Ready CLI**: Added `amnis update`, `amnis doctor`, `amnis vpn set`, `amnis collect`, split 2 MB rotating logs, and SOPS + `age` secrets workflow.
- **Hardware Soak Validation**: Verified 66-hour continuous zero-leak soak on KN-1011 (`MT7621` MIPSle, KeeneticOS 5.1.5) and full E2E + zero-drift uninstall on KN-1811 (`MT7622` ARM64, KeeneticOS 5.2).

### Phase 5: Architectural, Security & Documentation Overhaul
- **Toolchain Upgrade (Go 1.27.4)**: Upgraded Go and CI Docker builders (`cross-builder` + `mips-builder` with Tailscale Go 1.27.4); zero CVEs via `govulncheck`.
- **Netstack Consolidation**: Unified all Netlink route, rule, link, and `hash:net` IPSet operations onto `github.com/vishvananda/netlink` (removed 6 redundant dependencies), fixed TOCTOU in `WaitInterface`, and added `CONNMARK --nfmask 0xff --ctmask 0xff`.
- **Pure-Domain Core & Fixed L3 CIDR Engine**: Decoupled `internal/core/dns` from `rci`/`netstack` (extracted `internal/platform/keenetic/`), added TCP DNS + `Header.ID` validation + synchronous 200ms `AddBatch` + opt-in plaintext fallback, and wired `ULM L3Engine` directly to kernel `amnis_unlock` on `Boot()` and `RefreshAll()`.
- **Hardened Supply Chain & CLI**: Added fail-closed SHA-256 verification and `.bak` rollback in `amnis update`, `scripts/install.sh`, and `cmd/amnis-testbench`; unified `S96amnis` log rotation and targeted `awg0.sock` cleanup; moved all mocks into `internal/testutil/`.
- **Strict Meta-Tests & Diátaxis Docs**: Added AST guards for Clean Architecture DIP, MIPS 64-bit atomic alignment, zero prod mocks, `//nolint` justifications, and canonical log keys; consolidated all Diátaxis engineering documentation.

### Phase 6 (`v0.50.0`): Live KN-1011 Hardware Validation, Hardening & Built-in AI List
- **Cold-Boot & Anti-Blackhole Hardening**: Added `ECONNREFUSED`/`io.EOF` retries in RCI client, 90s cold-boot RCI readiness wait in `amnis start`, `amnis_is_running()` (`/proc/$pid/cmdline`) guard in `100-amnis-dns`, and instant DNAT flush in `S96amnis stop` to prevent DNS blackholes when the daemon is stopped.
- **KeeneticOS 5.x Native Web UI Integration**: Switched Split Wi-Fi provisioning to `POST /rci/mws/wlan` + `ip nat <BridgeID>` (with legacy `AccessPoint*` fallback for 4.x) so `Keenetic-Amnis` (`br2`) is natively visible and manageable in Keenetic Web UI.
- **Userspace `awg0` PMTU & AmneziaVPN Parser Fixes**: Resolved `$PRIMARY_DNS`/`$SECONDARY_DNS` template placeholders in AmneziaVPN `vpn://` profiles and added bidirectional `TCPMSS --clamp-mss-to-pmtu` on `awg0` (`MTU 1340`) in both `FirewallManager` and `100-amnis-dns`.
- **Built-in Curated AI & Developer List**: Embedded `amnis-ai-dev` (`go:embed` -> `/opt/etc/amnis/ai_domains.list`, 90 curated AI platform, IDE, OAuth, and registry domains) into ULM defaults with auto-sync on setup and daemon start.
- **Live Hardware Validation (`KN-1011`, MIPSle softfloat, KeeneticOS `5.1.10`, `4.9-ndm-5`)**: Verified full cold reboot (`awg0` UP in `927ms`), `amnis doctor` 5/5, bare-network E2E across 23+ endpoints (`AAAA=0` anti-bypass on UDP+TCP), L3 CIDR `hash:net` auto-injection, `TCPMSS` clamping (`1.04 MB` payload), RFC1918 LAN bypass, and `S96amnis stop` anti-blackhole.

---

## Upcoming Milestones

### Phase 7 (`v0.51.0`+): Multi-Profile PBR, Entware `.ipk` & Production Stabilization
- [x] **Multi-profile policy routing (`route_id` 1..16)**: Deterministic mapping to dedicated routing tables (`100..115`), fwmarks (`0x64..0x73/0xff`), priorities (`90..105`), and kernel `hash:net` IPSets (`amnis_unlock`, `amnis_unlock_2`, ...), wired end-to-end across ULM L7/L3, DNS snooping, `FirewallManager`, `PBRManager`, `UserspaceProvisioner`, and `NativeProvisioner`.
- [x] **Native Entware `.ipk` packaging**: Added `scripts/build-ipk.sh` and automated `mipsel-3.4` + `aarch64-3.10` `.ipk` release asset publishing alongside `.tar.gz` and `scripts/install.sh`.
- [x] **CLI & OTA polish**: Added `amnis ulm remove-list`, transactional `.bak` rollback + smoke-check + readiness wait in `amnis update [--force]`, auto-sync of `S96amnis`, and in-place upgrade mode in `scripts/install.sh`.
- [x] **KN-1811 live ARM64 Native `nwg0` pilot (`v0.51.1` → `v0.53.0`) & built-in `amnis-youtube` (`v0.52.0`)**: Added `SystemProvisioner` for router-owned tunnels (`Wireguard0`/`nwg0` with `ReconcilePBR` + `Probe` preserving existing policies), non-destructive `stop`/`restart` preserving router DNS/IPv6, PPPoE WAN IPv6 disable, RCI `KeepaliveInterval`, and embedded 41-domain `amnis-youtube` list; verified ~60h zero-leak soak on KN-1811 (`VmRSS 18.1 MB`, `go_heap 1.3 MB`, `207.3 GB` RX), upgraded OTA to `v0.53.0`, and cleanly uninstalled legacy KVAS stack (`-15 MB` flash).
- [x] **Built-in curated Telegram ecosystem list (`amnis-telegram`, `v0.53.0`)**: Embedded mixed L7+L3 list (`internal/platform/deploy/keenetic/telegram_domains.list`, 22 domains + 10 BGP-verified official Telegram DC IPv4 CIDRs) across `deploy`, ULM marketplace defaults, preset/TUI setup, and daemon/CLI auto-sync; verified live on both KN-1011 (`awg0`) and KN-1811 (`nwg0`).
- [x] **Userspace `awg0` handshake freshness watchdog (`supervisor`)**: Detect stale WireGuard/AmneziaWG handshake (`> 4m` via UAPI `last_handshake_time_sec`, `3m` startup grace) and trigger flap-guarded (`2` consecutive failures, `2m` cooldown) targeted `amneziawg-go` self-healing recovery (`supervisor.SelfHealer`) to prevent silent tunnel stalls like the KN-1011 incident.

### Phase 8: ULM 2.0 (Catalog & Expanded Lists) & Relay (Cascade Connection)
- [x] **Unified declarative list catalog (`lists/catalog.yaml` + `embed.FS`)**: Single source of truth (`internal/core/ulm/catalog`) wired across `deploy`, CLI (`amnis ulm catalog|add-list|update`), Setup Wizard, presets, and daemon auto-sync; added `task lists:lint` validator (duplicates, TLD safety, public IPv4 CIDR validity, unlock/bypass conflicts, IPSet `maxelem` budget).
- [x] **Structured & expanded curated lists**: 13 curated built-in lists — default-enabled core categories (`amnis-ai-dev`, `amnis-dev-tools`, `amnis-youtube`, `amnis-music`, `amnis-telegram` L7+L3, `amnis-discord`, `amnis-meta`, `amnis-x`, `amnis-ru-bypass` at `route_id=0` with strict `RouteBypass` precedence in Radix engine + L3 CIDR skip) + optional categories (`amnis-streaming`, `amnis-calls`, `amnis-social-other`, `amnis-gaming`, external community providers). Flat categorized checklist in setup.
- [x] **Independent SHA-256 OTA list feed**: Implemented fail-closed `FeedManifest` (`BuildManifest` + `UpdateFromFeed`) with `.ota` marker preservation and `amnis ulm update [--feed-url]`, ready for GitHub Pages `/lists/manifest.json` publishing in Phase 11.
- [x] **Relay (Cascade Connection) support**: Store optional `Relay { enabled, host, port }` on `ActiveConnection` without mutating the source VPN profile; auto-import AmneziaVPN 5.1.1.10+ cascade fields in `pkg/parsers`; apply `EffectiveEndpoint()` in `NativeProvisioner` (`nwg0`) and `UserspaceProvisioner` (`awg0`); display guidance for `SystemProvisioner`; expose in CLI (`amnis vpn relay set|on|off|clear|status`, `amnis vpn set --relay`), setup wizard/presets, `amnis vpn list`, and `amnis status`.

### Phase 9: Control API, Embedded Svelte 5 WebUI, Dual Wizard & Per-Device Policies
- [x] **Unified setup service (`internal/core/setup/`) & thin Control API (`internal/platform/api/`)**: Shared validation/provisioning core for CLI and WebUI; API disabled by default (`webui.enabled: false` -> zero open ports/RAM); LAN-only bind (`br0:9780`), one-time setup token, `bcrypt` (cost 10) password auth + `HttpOnly; SameSite=Strict` cookie + CSRF + rate limiter, reset via `amnis webui passwd`, plus `GET/PUT /api/v1/dns/config` hot-apply.
- [x] **Embedded Svelte 5 WebUI (`web/` -> `//go:embed`, `33.5 KB` gzip, EN + RU i18n)**: Dual Wizard at install/setup (`[1] CLI` vs `[2] Web-UI`); Dashboard with live metrics ring-buffer (`VmRSS`, `go_heap`, `goroutines`, RX/TX, DNS QPS, handshake age); **Live DNS Inspector ("1-Click Domain Fixer")** via SSE with device/status filters & `DNS Settings` tab; Unlock Lists manager + `probe --trace`; VPN & Relay manager; Diagnostics (`doctor` + sanitized `collect` download).
- [x] **Per-Device Policies (`show ip hotspot`) & VPN RX/TX accounting**: RCI `show ip hotspot` device discovery + `AMNIS_DEVICES` MAC-based rules (`iptables -m mac --mac-source`, automatic `ipset hash:ip` fallback when `xt_mac` is absent) + `IP -> MAC` cache for DNS proxy (`Split`, `Full VPN (route_id N)`, `Direct Only`) + VPN-only `AMNIS_ACCT` RX/TX byte counters per device (zero impact on Direct WAN PPE).
- [x] **Hardware validation gate**: Verified RAM/heap overhead (`KN-1011` MIPSle softfloat: `15.6 MB` VmRSS / `2.35 MB` heap WebUI off vs `17.8 MB` VmRSS / `1.60 MB` heap WebUI on, `+2.2 MB` delta, `bcrypt` `0.77s`; `KN-1811` ARM64: `18.6 MB` VmRSS / `1.79 MB` heap WebUI on) and live `xt_mac` (`AMNIS_DEVICES` + `AMNIS_ACCT`) on both KN-1011 (MIPSle) and KN-1811 (ARM64).

### Phase 10: OSS Brand, README & Docs Benchmark (Docker-Level Presentation)
- [x] **Comprehensive OSS benchmark**: Analyzed `README.md`, docs sites, visual assets, and release notes of top-tier OSS projects (Docker, Tailscale, Caddy, Traefik, AdGuardHome, `gh`) and niche tools (AmneziaVPN/AWG, Podkop, Magitrickle, XKeen, KVAS).
- [x] **Visual identity & documentation site**: Created dark/light SVG logos, hero banners & CLI terminal preview (`assets/`), flagship bilingual `README.md` + `README.ru.md` (Keenetic compatibility matrix, KN-1011/KN-1811 soak benchmarks, design philosophy & non-goals), VitePress docs site generated directly from `docs/` (`task docs:build`), Issue/PR templates, `CODE_OF_CONDUCT.md`, and `CHANGELOG.md`.

### Phase 11: Clean Public GitHub Launch (`github.com/AmnisProject/amnis` `v1.0.0`)
- [x] **Module & distribution migration**: Renamed Go module to `github.com/AmnisProject/amnis`; switched `cmd_update.go` (GitHub API + Gitea fallback), `scripts/install.sh` (rate-limit-free `/releases/latest` redirect), `scripts/build-ipk.sh`, and `.goreleaser.*.yaml` to GitHub Releases + Keyless Sigstore Cosign.
- [x] **Public GitHub CI/CD & supply chain**: Added GitHub Actions workflows (`ci.yml`, `docker-mips-builder.yml` -> `ghcr.io/amnisproject/{mips,cross}-builder`, `release.yml` with public `amneziawg-go` 3.1+ build, SBOM + Keyless Cosign + `actions/attest-build-provenance@v2`, and `pages.yml` publishing Docs `/`, Entware `opkg` feed `/opkg`, and ULM 2.0 SHA-256 OTA feed `/lists` via `cmd/amnis-feedgen`).
- [x] **Final `v1.0.0` publication**: Clean public OSS release on `github.com/AmnisProject/amnis` with zero-leak audit (`gitleaks` 0 findings), public GHCR builder images, keyless Sigstore Cosign signatures, SPDX SBOMs, and automated GitHub Pages (`/`, `/lists`, `/opkg`).

### Post-1.0 (`v1.1`+)
- [x] **Multi-tunnel & Relay failover (`v1.1.0`, hardware-validated on KN-1011 & KN-1811)**: Non-destructive `FailoverController` (`relay_fallback` | `backup_profile` | `both`), anti-flap cooldown, optional `auto_failback`, CLI (`amnis vpn failover`), Control API (`GET/PUT /api/v1/vpn/failover`), and WebUI (`VpnFailoverCard.svelte`).
- [x] **Built-in Go DoH, Private Split-DNS, Site-to-Site RFC1918 & Platform Abstraction (`v1.1.0`, hardware-validated on KN-1011 & KN-1811)**: Extracted `PlatformPaths` + narrow router contracts with `TestNoHardcodedOptPaths` AST guard; added zero-dependency RFC 8484 Go DoH client (verified live HTTP/2 TLS socket to `1.1.1.1:443` on MIPS32) and `SplitZoneRouter` in `internal/core/dns/`; added `AMNIS_S2S` Site-to-Site RFC1918 routing with LAN anti-lockout (`amnis route`, `/api/v1/network/subnets`, WebUI).
- [x] **OpenWrt monorepo target (`cmd/amnis-wrt/`, `v1.2.0` GA)**: Second binary built from the same monorepo sharing **88.1%** of production Go code (`internal/core/*`, `internal/cli/*`, `internal/platform/api/*`, `internal/platform/termui/*`, `lists/`, `pkg/parsers/`) and **100%** of the embedded Svelte 5 WebUI (`75.8 KB gzip`, auto-adapting via `platform` / `supports_split_wifi` capabilities), backed by a native `fw4` / `nftables` Data Plane (`table inet amnis`, interval sets, `procd`, `ubus`/leases/ARP) with strict AST compile-time isolation (`TestPlatformIsolation`). Validated end-to-end on Proxmox VE (`128 MB RAM`) across **OpenWrt `23.05.5`, `24.10.8`, and `25.12.6`** (`30/30` stages, live SHA-256 OTA upgrade, `VmRSS 11.9–16.0 MB`, `amnis doctor 5/5` cold & post-reboot) and on **Keenetic KN-1811 Ultra** (`v1.2.0` GA OTA + `doctor 5/5`), shipping 34 release assets via GoReleaser v2 (`.goreleaser.openwrt.yaml`), OpenWrt `.ipk` packaging (`scripts/build-openwrt-ipk.sh`), and POSIX `opkg`/`apk` installer (`scripts/install-openwrt.sh`).
- [ ] Extended automated soak metrics export from `amnis-testbench`.

---

## Deprecated Architectural Directions (Never Reintroduce)

- **Legacy WireGuard & AmneziaWG `< 3.1` (`1.0`, `1.5`, `2.0`)**: Vulnerable to active/passive TSPU DPI fingerprinting.
- **TCP Proxy Engines (`Xray`, `VLESS`, `Shadowsocks`, `sing-box`) & External `SmartDNS`**: High RAM overhead and poor TSPU resilience compared to AWG 3.1+ Mode A + built-in Go DNS Micro-Proxy.
- **`opkg dns-override` / direct `:53` binding**: Unreliable across KeeneticOS firewall reloads; permanently replaced by NDM hook `100-amnis-dns` -> `127.0.0.1:9753`.
- **Heavy TUI/WebUI frameworks (`bubbletea`, `Templ`/`HTMX`)**: Replaced by the zero-dependency Native ANSI CLI for `< 1 MB` MIPS heap.

---

## See Also

- [Documentation Hub](index.md)
- [Amnis Architecture](explanation/amnis-architecture.md)
- [Hardware Validation Pipeline](how-to/hardware-validation-pipeline.md)
