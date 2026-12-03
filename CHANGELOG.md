# Changelog

All notable changes to **Amnis** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- Synchronized engineering documentation, CLI/config reference, ULM input formats, and bilingual READMEs with `v0.62.0` features ahead of public `v1.0.0` launch.

---

## [0.62.0] - 2026-12-02

### Added
- Category `tags` selection for custom and external lists in Control API and WebUI (`ListEditorCard.svelte`).
- Debounced (450 ms) auto-save for catalog list toggles in WebUI (`Lists.svelte`) with flush-on-destroy.
- Mobile sort bar and per-device VPN traffic display in `Devices.svelte`.

### Changed
- Redesigned mobile DNS log cards (`DnsInspector.svelte`) into a clean 3-row layout and aligned the 6 Protection & Routing cards on `Dashboard.svelte`.
- Enabled "Online only" device filter by default in `Devices.svelte`.

---

## [0.61.0] - 2026-12-02

### Added
- **FastNAT-Safe `ConntrackAccountant` (`internal/core/devices/conntrack_acct.go`)**: Samples `/proc/net/nf_conntrack` (`mark=100..115`) every 5 s for ~96–99% accurate per-device VPN RX/TX accounting while keeping Keenetic FastNAT/PPE enabled (~0.15–0.2% CPU), with `AMNIS_ACCT` retained as fallback.
- Denser `Dashboard.svelte` layout with Top VPN Consumers, online device count, `BlockQUIC` indicator, and Go Heap / goroutine stats.

---

## [0.60.0] - 2026-12-02

### Added
- **VPN-Scoped QUIC Blocking (`BlockQUIC` / `AMNIS_QUIC`)**: Rejects `UDP/443` (`icmp-port-unreachable`, fallback `DROP`) strictly for VPN-marked flows (`0x64..0x73/0xff`) to fix SmartTube/AndroidTV playback over AWG tunnels without affecting Direct WAN; hot-applied via WebUI and `amnis dns quic on|off`.
- **System `Wireguard*` Cascade Relay**: Extended `SystemProvisioner` with RCI `ExecuteRaw` endpoint relay and `orig_endpoint` capture/rollback.
- **Async Service Controls**: Non-blocking `POST /api/v1/service/{restart,pause,resume}` (`HTTP 200` + `Flush()` before restart) with reconnect polling in WebUI.
- `isDirty` save state in `Vpn.svelte` and accurate RCI device traffic reporting.

---

## [0.59.1] - 2026-12-02

### Added
- **CLI Parity**: `amnis probe --trace` (`Matched List`), `amnis ulm add-list --bypass` + GitHub `blob -> raw` URL normalization, `amnis vpn set|apply --backend auto|native|userspace`, secret-free `amnis vpn inspect [--json]`, `amnis logs --level`, and `ForceDoH OFF` warning in `amnis status`.

---

## [0.59.0] - 2026-12-02

### Added
- Full UX overhaul across all 6 WebUI tabs (`72 KB` gzip embedded Svelte 5 SPA): DNS telemetry (`avg_latency_ms`, `blocked_aaaa`, per-upstream stats), `MatchWithSource` (`list_name`), custom/external list CRUD + SSRF-safe preview, VPN backend selector & secret-free inspector, and System Info/Logs API.
- Extended ULM 2.0 format support (`normalizer_formats.go`): `dnsmasq`, Clash/Surge, `v2fly`/`geosite`, JSON lines, and GitHub `blob -> raw` conversion.

### Fixed
- RCI `last-handshake` relative-seconds vs epoch parsing, `awg0` UAPI probing, `hub.TickLoop` startup order after `orchestrator.Start`, self `:9753` exclusion in KVAS audit, and piped stdin password reading.

---

## [0.58.0] - 2026-12-02

### Added
- 1-click WebUI OTA updates (`/api/v1/update/{check,apply}`), Setup Wizard port fallback, eye-toggle password confirmation, and improved background `amnis start` handling (`v0.58.1`).

---

## [0.57.0] - 2026-12-02

### Added
- Visual brand identity (`assets/logo-{dark,light}.svg`, `assets/banner-{dark,light}.svg`, `assets/logo-mark.svg`, `assets/cli-preview.svg`, `assets/webui-preview.svg`).
- Flagship bilingual `README.md` (EN) + `README.ru.md` (RU) with Keenetic hardware matrix, verified soak benchmarks, and design philosophy / non-goals.
- OSS governance templates (`CODE_OF_CONDUCT.md`, `.github/ISSUE_TEMPLATE/*`, `.github/PULL_REQUEST_TEMPLATE.md`) and VitePress documentation site over `docs/`.
- Live QA fixes for desktop navbar, mobile card tables, 1-click theme switching, and fast CLI RCI timeout (`v0.57.1`).

---

## [0.56.0] - 2026-12-02

### Added
- Compact ANSI QR code rendering in the Dual Setup Wizard and `amnis webui enable` for instant mobile onboarding to the LAN WebUI.

---

## [0.55.0] - 2026-12-02

### Added
- **Embedded Svelte 5 WebUI (`//go:embed`, `33.5 KB` gzip, EN + RU)**: Dashboard with live telemetry ring-buffer (`VmRSS`, `go_heap`, `goroutines`, RX/TX, DNS QPS, handshake age), Live SSE DNS Inspector ("1-Click Domain Fixer") with device/status filters, DNS Settings tab (`GET/PUT /api/v1/dns/config`), Unlock Lists manager + `probe --trace`, VPN & Cascade Relay manager, Per-Device MAC Policies, and Diagnostics (`doctor` + redacted `collect` download).
- **LAN-Only Control API (`internal/platform/api/`)**: Disabled by default (`webui.enabled: false` -> `0` open ports / `0` extra RAM), binds strictly to `br0:9780` with one-time setup token, `bcrypt` (cost 10) password auth, `HttpOnly; SameSite=Strict` session cookies, CSRF guard, and rate limiting.
- **Per-Device Policies & VPN Accounting (`amnis devices`)**: RCI `show ip hotspot` LAN client discovery, `AMNIS_DEVICES` MAC-based routing (`iptables -m mac --mac-source` with automatic `ipset hash:ip` fallback when `xt_mac` is absent), `IP -> MAC` DNS proxy cache (`Split`, `Full VPN`, `Direct Only`), and VPN-only `AMNIS_ACCT` RX/TX byte counters preserving Direct WAN PPE offload.
- **Unified Setup Engine (`internal/core/setup/`) & Dual Wizard**: Shared provisioning core powering `[1] Native ANSI CLI` and `[2] LAN WebUI` setup modes.

---

## [0.54.0] - 2026-12-01

### Added
- **ULM 2.0 Declarative Catalog (`lists/catalog.yaml` + `embed.FS`)**: 13 curated built-in lists (`amnis-ai-dev`, `amnis-dev-tools`, `amnis-youtube`, `amnis-music`, `amnis-telegram` L7+L3, `amnis-discord`, `amnis-meta`, `amnis-x`, `amnis-ru-bypass` at `route_id=0` with strict bypass precedence, plus optional `amnis-streaming`, `amnis-calls`, `amnis-social-other`, `amnis-gaming`) and `task lists:lint` validator.
- **Independent SHA-256 OTA List Feed**: Fail-closed `FeedManifest` (`amnis ulm update [--feed-url]`) with `.ota` marker preservation.
- **Cascade Relay Support (`amnis vpn relay`)**: Non-destructive `Relay { enabled, host, port }` overlay on `ActiveConnection` with automatic import from AmneziaVPN 5.1.1.10+ cascade profiles.

---

## [0.53.0] - 2026-12-01

### Added
- Built-in mixed L7+L3 Telegram list (`amnis-telegram`: 22 domains + 10 BGP-verified official Telegram DC IPv4 CIDRs).
- Userspace `awg0` handshake freshness watchdog (`supervisor.SelfHealer`) detecting stale handshakes (`> 4m` via UAPI) with flap-guarded recovery.

---

## [0.52.0] - 2026-11-29

### Added
- Built-in `amnis-youtube` curated list (41 domains across Web, Mobile, Smart TV, Cast, Music, and GGC/GVT CDNs).
- `SystemProvisioner` for router-owned KeeneticOS 5.2+ WireGuard/AWG tunnels (`nwg0`), non-destructive `stop`/`restart`, PPPoE WAN IPv6 disable, and RCI `KeepaliveInterval` enforcement.

---

## [0.51.0] - 2026-11-26

### Added
- **Multi-Profile Policy-Based Routing (`route_id` 1..16)**: Deterministic mapping to routing tables `100..115`, fwmarks `0x64..0x73/0xff`, priorities `90..105`, and kernel `hash:net` IPSets (`amnis_unlock`, `amnis_unlock_2`, ...).
- **Native Entware `.ipk` Packaging**: Automated `mipsel-3.4` and `aarch64-3.10` `.ipk` release artifacts alongside `.tar.gz`.
- Transactional `.bak` rollback, smoke-check, and readiness wait in `amnis update [--force]` plus `amnis ulm remove-list`.

---

## [0.50.0] - 2026-11-26

### Added
- Built-in `amnis-ai-dev` list (90 curated AI & coding-agent domains).
- Cold-boot RCI readiness wait (90s), `ECONNREFUSED`/`io.EOF` RCI retries, `amnis_is_running()` guard in `100-amnis-dns`, and instant DNAT flush in `S96amnis stop` (anti-blackhole hardening).
- Native KeeneticOS 5.x Web UI Split Wi-Fi provisioning (`POST /rci/mws/wlan`) and bidirectional `TCPMSS --clamp-mss-to-pmtu` on `awg0`.
- Go `1.27.4` & Tailscale Go `1.27.4` toolchain upgrade, unified `vishvananda/netlink` data plane, TCP DNS support, synchronous 200ms IPSet injection, and strict AST meta-tests.

---

## [0.49.1] - 2026-11-09

### Added
- Strict **AmneziaWG 3.1+ Mode A** mandate across native (`nwg0`) and userspace (`awg0`) paths (permanent retirement of legacy WG, AWG `< 3.1`, Xray/VLESS, `sing-box`, and SmartDNS).
- Zero-dependency Native ANSI CLI (`amnis setup`, `amnis status`, `amnis doctor`, `amnis collect`, `amnis update`), Split Wi-Fi (`br2`), split 2 MB rotating logfmt logs, and 66-hour zero-leak soak verification on Keenetic Giga `KN-1011` (MIPSle).
