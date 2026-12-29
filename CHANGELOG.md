# Changelog

All notable changes to **Amnis** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.2.20] - 2026-12-30

### Added
- **Rolling 24-Hour VPN Traffic Window & Router Host Telemetry (`internal/core/telemetry/`, `internal/core/devices/`)**:
  - Added a 24-hour rolling hourly ring in `telemetry.VPNProvider` (`vpn_rx_24h_bytes`, `vpn_tx_24h_bytes`) and `devices.ConntrackAccountant` (`conntrack_window.go`) so both Dashboard **VPN Traffic** totals and **Top VPN Consumers (24h)** share the same 24-hour window as **Top DNS Clients (24h)** with zero Flash writes.
  - Added router host uptime (`system_uptime` from `/proc/uptime`) and `cpu_cores` (`runtime.NumCPU()`) to `SystemSnapshot`.

### Changed
- **Clearer Router Resources & Compact Failover Form (`web/src/pages/Dashboard.svelte`, `web/src/components/VpnFailoverCard.svelte`, `web/public/sw.js`)**:
  - Clarified **Router Resources** tiles: **Amnis Uptime** now displays the daemon uptime with `Router: <uptime>` underneath; **CPU Load** adds `1m · 5m · 15m · <N> cores` and a contextual `<HelpTip>`; **Router RAM** aligns used MB, percentage, and bar fill with free MB in the header.
  - Compacted **Multi-Tunnel & Relay Auto-Failover** numeric inputs (`Fail threshold`, `Cooldown`, and inline `Auto-failback every [N] min`) into a single responsive tuning bar with fixed-width inputs and units instead of stretching short numbers across full 3-column tracks; bumped Service Worker cache to `amnis-shell-v9`.

---

## [1.2.19] - 2026-12-30

### Added
- **24-Hour Rolling Top DNS Clients Telemetry (`internal/core/dns/client_stats.go`, `internal/core/telemetry/types.go`, `internal/cli/daemon_helpers.go`, `internal/platform/api/sse_hydrate.go`)**:
  - Added a bounded 24-hour per-client DNS query counter (`24` hourly buckets, capped at `128` clients/hour for MIPSle & OpenWrt RAM safety) exposed as `snapshot.dns.top_clients` across Keenetic and OpenWrt targets.
  - Seeded the 24-hour client tracker from `amnis-queries.log` on daemon startup alongside Live DNS Inspector hydration so top clients survive restarts.

### Changed
- **Symmetrical Dashboard Cards & Zero-Scroll 1080p Desktop Fit (`web/src/pages/Dashboard.svelte`, `web/src/App.svelte`, `web/src/components/Sparkline.svelte`, `web/public/sw.js`)**:
  - Aligned **VPN Traffic** and **DNS Latency** cards into an identical 4-layer vertical rhythm on desktop: unified `.kpi-head` rate/summary pill (displaying the active DNS resolver and query count), equal 3-column `1fr` KPI metrics (`22px`), matching `48px` sparklines, and mirrored `.sub-box` lists (**Top VPN Consumers** vs clickable **Top DNS Clients (24h)** filtering directly into the Live DNS Inspector).
  - Trimmed excess desktop vertical padding across `App.svelte` and `Dashboard.svelte` so the full Overview page and AGPL-3.0 footer fit comfortably inside a `1920×1080` browser viewport without micro-scrolling, while preserving the mobile/PWA layout (`≤ 860px`) unchanged; bumped Service Worker cache to `amnis-shell-v8` (`92.2 KB gzip`).

---

## [1.2.18] - 2026-12-29

### Added
- **Opt-in S2S Router Access (`allow_router_input`, `A-5`, `internal/core/config/subnets.go`, `internal/platform/netstack/firewall_s2s.go`, `internal/platform/openwrt/nft_firewall_fw4.go`, `internal/cli/route.go`, `web/src/components/SiteToSiteCard.svelte`)**:
  - Added opt-in `allow_router_input` (default `false`) to `network.site_to_site_subnets`, CLI (`amnis route add --allow-router`), Control API (`PUT /api/v1/network/subnets`), and WebUI (`SiteToSiteCard.svelte`).
  - Opens strictly scoped `INPUT` access (`filter/AMNIS_INPUT` → `AMNIS_S2S_ROUTER_IN` on Keenetic, `inet fw4 input` + `/usr/share/nftables.d/chain-pre/input/100-amnis-vpn-input.nft` on OpenWrt) so roaming VPN clients in trusted S2S CIDRs can reach the router itself (WebUI/SSH/DNS) without weakening `security-level public`.

### Fixed
- **Keenetic Native VPN Auto-Failover & Clean RCI Peer Replacement (`A-1`, `internal/platform/keenetic/keeneticvpn/`, `internal/core/vpn/failover*.go`)**:
  - Updated `NativeProvisioner.Probe()` to inspect `GetInterfaceSnapshot` (`Wireguard.Peer[].LastHandshake` / `Online`) and implemented `HasLiveHandshake()`, enabling automatic failover on native KeeneticOS 5.2+ tunnels when a peer goes stale or DPI-blocked.
  - Recreated `Wireguard<N>` cleanly before `EnsureInterface` when switching to a backup profile with a different `PublicKey` or `wireguard.asc` parameters (preventing duplicate `0.0.0.0/0` peers in RCI) and added rollback on `WaitInterface`/`applyPBR` failure.
  - Hardened `FailoverController.tryFailback()` to verify a live handshake on the primary slot before finalizing failback, immediately reverting to the working standby tunnel if the primary is still unreachable.
- **PWA Service Worker Cache Poisoning Guard (`A-2`, `internal/platform/webui/embed.go`, `web/public/sw.js`)**:
  - Returned `404 Not Found` with `Cache-Control: no-store` for missing `/assets/*` and file-extension paths instead of SPA `index.html` fallback.
  - Hardened `sw.js` (`amnis-shell-v7`) to refuse caching `text/html` responses under `/assets/*` or icon assets and normalized icon cache keys across `?v=` query strings.
- **OTA Updater Transport Hardening & Single-Rename Flash Safety (`A-3`, `cmd/amnis/cmd_update.go`, `internal/platform/updater/`)**:
  - Removed the bare `otaHTTPClient` override in CLI `amnis update`; hardened `DefaultHTTPClient()` with TLS 1.2+, `Proxy: nil`, SSRF `SafeDialContext`, HTTPS-downgrade rejection, and GitHub redirect host allowlisting.
  - Replaced two-step `.bak` rename with `os.CreateTemp`, in-place `os.Link`/copy backup, single atomic `os.Rename(tmp, dst)`, and directory `fsync` so power loss mid-OTA never leaves Flash without `/opt/sbin/amnis`.
- **`S96amnis` Process Safety & Installer Hardening (`A-4`, `M-8`, `internal/platform/deploy/keenetic/S96amnis`, `scripts/install*.sh`)**:
  - Enforced canonical `/opt/sbin/amnis` with `-x "$APP_BIN"` and `/proc/$pid/cmdline` verification in `start-stop-daemon -K` (including `-s 9`), plus atomic `mkdir` start locking.
  - Added pre-replace `"${AMNIS_BIN}.new" version` smoke check to `scripts/install.sh`, strict SemVer validation for `AMNIS_VERSION`, `-T` timeouts in `wget`/`uclient-fetch`, `tolower()` SHA-256 comparison, and `EXIT INT TERM HUP` cleanup traps.
- **Site-to-Site Drift Watchdog, `OUTPUT` Parity & OpenWrt Teardown (`A-5`, `internal/core/diag/doctor_firewall.go`, `internal/platform/netstack/firewall_s2s.go`, `internal/platform/openwrt/nft_firewall_rules.go`)**:
  - Validated root `FORWARD -> AMNIS_FORWARD` and `INPUT -> AMNIS_INPUT -> AMNIS_S2S_ROUTER_IN` jumps in `CheckKeeneticMangleDrift` and `amnis doctor [3/5]`.
  - Switched `AMNIS_S2S` terminal target to `-j ACCEPT`, added `mangle OUTPUT -> AMNIS_S2S`, ensured position `#1` in `AMNIS_MANGLE` across NDM flush retries, prevented silent teardown on unresolved interface, and ensured OpenWrt clears `fw4` S2S rules when removing the last subnet even with empty `masqIfaces`.
- **DNS RCODE Failover, `SO_MARK` Probes & Core/API/WebUI Hygiene (`A-6`, `M-1..M-9`, `LOW`)**:
  - Added `SERVFAIL`/`REFUSED` RCODE failover across DoH, UDP, and TCP DNS relays without pinning failed DoH upstreams; added `SO_MARK` (`0x64`) alongside `SO_BINDTODEVICE` in VPN latency/trace probes; eliminated shared `SetReadDeadline` race and added `50ms` error backoff in UDP/TCP DNS loops.
  - Made `config.Manager.Load()` fail-closed on non-`ENOENT` I/O/corruption errors (preserving `PasswordHash`) and tracked file `Size()` in `ReloadIfModified()`; switched `ulm.L3Engine` to `netip.Prefix.Overlaps(...)` and trimmed leading dots in `dnsmasq` lines; added `0.0.0.0/8` to `network.isBlockedIP` and loopback/link-local guards on custom DoH URLs; fixed `AddRule` `Mask` comparison and `RuleList` error handling.
  - Hardened Control API: fail-closed `rateLimiter` with IPv6 `/64` normalization, trailing JSON token rejection, `SanitizeSecrets` on `SanitizeAmnisJSON` and `/api/v1/system/logs` (quoted values, `wpa-psk`, `amnis_sid`, `Cookie:`, URL credentials), strict profile filename validation without silent overwrite (`409`), `route_id` upper bound, and list slug collision checks (`409`).
  - Hardened WebUI (`M-7`): added `waitForReconnect()` after service restarts in `Vpn.svelte`/`VpnFailoverCard.svelte`, `reqSeq`/`cancelled` async guards, removed duplicate startup `GET /api/v1/dns/config`, prevented duplicate `PUT` in `Lists.onDestroy`, validated `relayPort`, guarded `source_url` via `safeExternalUrl`, skipped non-monotonic timestamps in `Dashboard.svelte`, and preserved dirty edits on reload.
  - Hardened CI builder Dockerfiles (`M-9`): replaced `curl ... | sh` with SHA-256 verified release tarballs and OCI `cosign` copies.

---

## [1.2.17] - 2026-12-28

### Fixed
- **Unified Built-in ULM List Paths & Automatic Legacy Migration (`BUG-15`, `lists/catalog.yaml`, `internal/core/ulm/catalog/`, `internal/cli/`, `cmd/`)**:
  - Unified all 10 built-in `local_path` entries in `lists/catalog.yaml` to the flat `ConfigDir` layout (`/opt/etc/amnis/<file>`) matching `Entry.ResolvedLocalPath()` and enforced flat paths in `ValidateCatalog` (`task lists:lint`).
  - Added idempotent `NormalizeBuiltinProviderPaths` / `MigrateBuiltinProviderPaths` (plus legacy `/lists/` path recognition in `ByLocalPath`) invoked on daemon startup (Keenetic & OpenWrt), `amnis ulm sync`, `amnis ulm update`, and WebUI list updates so existing routers automatically migrate legacy `/opt/etc/amnis/lists/amnis-*.list` entries in `amnis.json` and read the exact files updated by SHA-256 OTA feeds.
- **Direct Service Command Readiness Wait & `S96amnis` Cleanup (`BUG-16`, `cmd/amnis/`, `cmd/amnis-wrt/cmd_service.go`, `internal/platform/deploy/keenetic/S96amnis`)**:
  - Routed direct `amnis service start|restart|pause|resume`, `amnis start` background launch, and OpenWrt `service start|restart` through readiness-marker cleanup + `waitDaemonReady` (`12s`), eliminating post-restart races in `amnis service restart && amnis doctor`.
  - Cleared `/var/run/amnis.ready` in `S96amnis stop` (including `kill -9` fallback) and `uninstallService`.
- **Full DNS Query Log Hydration Metadata (`BUG-17`, `internal/core/dns/`, `internal/platform/api/sse_hydrate.go`, `internal/platform/logger/constants.go`)**:
  - Emitted compact optional attributes (`device`, `list`, `route_id`, `upstream`, up to 4 `ips`) via `LogAttrs` in `component=dns-query` records and parsed them back in `parseDNSQueryLogLine()` so post-restart hydrated cards in **DNS Query** preserve matched list pills, resolved IPs, device names, and upstreams.
- **WebUI OTA Built-in List Feed Parity (`BUG-18`, `internal/platform/api/handlers_ulm.go`, `cmd/amnis/cmd_webui.go`, `cmd/amnis-wrt/cmd_daemon_wiring.go`)**:
  - Wired `ULMFetcher` into `api.Deps` and updated `POST /api/v1/ulm/update` to run SHA-256 verified `cat.UpdateFromFeed` for active built-in lists (with legacy path migration) before hot-reloading external lists.
- **DNS Inspector Built-in DoH Label & Log Permissions (`BUG-19`, `web/src/pages/DnsInspector.svelte`, `web/public/sw.js`, `internal/platform/logger/rotating_file.go`)**:
  - Mapped `builtin-doh` upstream labels through `t('dnsUpstreamBuiltinDoh')` in `DnsInspector.svelte` (matching `Dashboard.svelte`), bumped `sw.js` cache to `amnis-shell-v6`, and enforced `0600` permissions on existing and rotated log files via `Chmod`.

---

## [1.2.16] - 2026-12-28

### Fixed
- **Full Data-Plane Readiness Marker (`BUG-14` Follow-up, `internal/core/platform/paths.go`, `internal/platform/updater/version.go`, `cmd/amnis/`, `cmd/amnis-wrt/`, `internal/cli/update.go`)**:
  - Added `/var/run/amnis.ready` (`Paths.ReadyFile`), cleared on daemon bootstrap/teardown and before service restarts/OTA upgrades, and written atomically with the daemon PID only after the entire data plane (`awg0`/`nwg*`, `AMNIS_MANGLE`, `AMNIS_S2S`, `BlockQUIC`, device rules, and netfilter hooks) is operational.
  - Updated `DefaultWaitDaemonReady` to verify both a live matching PID in `ReadyFile` and TCP `:9753` responsiveness (or `ReadyFile` alone in `PAUSED` mode) and raised the restart/OTA readiness timeout to `12s`, eliminating the `1–2.2s` post-reload race in `amnis ulm sync && amnis doctor`.
- **Android PWA Manifest & Service Worker Cache (`web/public/manifest.webmanifest`, `web/public/sw.js`)**:
  - Removed the `sizes: "any"` SVG icon entry (`/favicon.svg`) from `manifest.webmanifest` (kept in `index.html` for browser tabs) to prevent Android WebAPK icon rasterization failures (`"Unable to install app"`), keeping clean PNG `192×192`, `512×512`, and `maskable 512×512` icons.
  - Bumped `sw.js` `CACHE_NAME` to `amnis-shell-v5` and added a `NetworkFirst` navigation handler for `/`.
- **Built-in Go DoH Telemetry Label (`internal/core/dns/events.go`)**:
  - Reported `Target: "builtin-doh"` (`Role: "doh"`) in `ExtendedStats()` when built-in Go DoH is active instead of `127.0.0.1:53`.

### Changed
- **Dashboard Symmetry & Human-Readable DNS Resolver (`web/src/pages/Dashboard.svelte`, `web/src/lib/i18n.svelte.ts`, `91.2 KB gzip`)**:
  - Removed the redundant full-width cyan VPN split bar inside the `DNS Latency` card and displayed `Via VPN` / `Direct` counts compactly beside average latency.
  - Mapped loopback `127.0.0.1:53` to human-readable EN/RU labels (`Router DNS (DoH)` / `Router DNS` / `Built-in DoH`) while preserving raw addresses for custom local upstreams.
  - Aligned `VPN Traffic` and `DNS Latency` into matching 4-layer cards (`header → KPI row → 58px Sparkline → bottom inset box`) so both desktop charts sit horizontally symmetrical.
- **Native Mobile Query Cards (`web/src/pages/DnsInspector.svelte`)**:
  - Replaced the table-grid mobile layout (`<= 720px`) with dedicated native cards featuring a status-colored left accent border, domain + route badge header, full-width non-truncating matched list pill, clean `device · time · ms · proto` metadata row (hiding noisy `127.0.0.1:53`), dedicated IP line, and aligned single-row action buttons.

---

## [1.2.15] - 2026-12-28

### Fixed
- **Live DNS Query Inspector History Hydration, Segment Context & SSE Eviction (`BUG-13`, `internal/platform/api/sse*.go`, `web/src/pages/DnsInspector.svelte`)**:
  - Hydrated `SSEBroker.recent` on Control API startup with up to the last `100` `component=dns-query` entries from `amnis-queries.log` so **DNS Query** retains recent history across daemon restarts and OTA upgrades.
  - Added `context` metadata (`anchor_interface`, `anchor_cidrs`, `active_clients_on_anchor`, `client_remote_ip`, `client_in_anchor`, `hydrated`) to `GET /api/v1/dns/recent` and surfaced an informative segment banner in `DnsInspector.svelte` for Split-Wi-Fi (`br2` vs `br0`) and zero-client states.
  - Raised `maxSSESubs` from `4` to `8` with oldest-subscriber eviction instead of silent `429` deadlocks across mobile PWA + desktop tabs, paired with an automatic `3.5s` `/api/v1/dns/recent` polling fallback in WebUI when SSE cannot connect.
- **CLI Daemon Reload Readiness Wait (`BUG-14`, `cmd/amnis/cmd_lifecycle.go`, `cmd/amnis-wrt/cmd_service.go`)**:
  - Waited up to `8s` via `waitDaemonReady` after Keenetic (`S96amnis`) and OpenWrt (`procd`) CLI restarts/starts so chained commands such as `amnis ulm sync && amnis doctor` observe a fully ready DNS proxy and data plane.

### Changed
- **WebUI Mobile DNS Inspector, Filter Lists Grid & DNS Latency Card (`UI-01`, `UI-02`, `UI-03`, `web/`, `90.0 KB gzip`)**:
  - **Mobile DNS Inspector (`UI-01`)**: compact toolbar with collapsible device filter and single-row horizontally scrollable status pills; redesigned mobile query cards with domain + route pill header, structured metadata chips (timestamp, latency, proto/upstream, matched list), visible resolved IP preview (`1–2 IPs +N`), client row, and equal-width quick-fix buttons.
  - **Filter Lists Geometry (`UI-02`)**: added `scrollbar-gutter: stable`, `min-width: 0; width: 100%` on grid tracks/panels/`.list-item`, non-shrinking badges, and a stable search + horizontally scrollable category toolbar to eliminate horizontal width jitter.
  - **Dashboard DNS Latency & Sparkline (`UI-03`)**: skipped zero-query idle ticks in `Sparkline.svelte` (dashed bridges, active-sample `min`/`max`, time-window label, touch/pointer scrubbing) and reworked the `DNS Latency` card with active `min`/`max` caption, visual **VPN vs Direct** split bar, and compact non-colliding upstream rows.

---

## [1.2.14] - 2026-12-28

### Fixed
- **iOS Standalone PWA Layout, Dynamic Island & Bottom Edge Hardening (`web/`, `86.4 KB gzip`)**:
  - Switched mobile (`<= 860px`) `.topbar` and `.mobile-tabbar` in `App.svelte` from translucent `sticky`/`backdrop-filter` chrome to solid opaque `position: fixed` bars (`--bg-card`) with `::before`/`::after` bleed aprons (`120px`) to eliminate Dynamic Island scroll-edge blur and bottom chin-gap/overscroll seams on iPhone Pro Max while keeping desktop (`> 860px`) unchanged.
  - Added `max-width: 100%; overflow-x: clip` on `html, body` and forced `min-height: 100vh` under `@media (display-mode: standalone)` / `html.pwa-standalone` (`App.svelte`, `Login.svelte`, `SetupWizard.svelte`) plus a `focusout` viewport re-anchor in `main.ts` after virtual keyboard dismissal.
  - Aligned `<meta name="theme-color">` and `manifest.webmanifest` with `--bg-card` (`#16181d` dark / `#ffffff` light), removed the CSP-blocked inline theme `<script>` from `index.html`, initialized saved theme & `prefers-color-scheme` sync in `ui.svelte.ts` on startup, added safe-area insets to `SetupWizard.svelte` / `Overlays.svelte`, and bumped `sw.js` cache to `amnis-shell-v4`.

---

## [1.2.13] - 2026-12-28

### Fixed
- **Default ULM OTA Feed Host Whitelist (`BUG-12`, `internal/platform/network/policy.go`)**:
  - Added exact host `amnisproject.github.io` to `network.NewDefaultPolicy().AllowedDomains` so `amnis ulm update` works out of the box against the default GitHub Pages feed (`https://amnisproject.github.io/amnis/lists/manifest.json`) on both Keenetic and OpenWrt while keeping arbitrary `*.github.io` origins blocked.
  - Added `TestTrustPolicy_AllowsCatalogURLs` in `internal/platform/network/policy_test.go` to ensure `manifest.json`, all built-in catalog artifacts, and all external catalog provider URLs stay aligned with `TrustPolicy`.

---

## [1.2.12] - 2026-12-28

### Fixed
- **Bidirectional Site-to-Site Inbound Forwarding (`BUG-11`, `internal/core/config/`, `internal/platform/netstack/`, `internal/platform/openwrt/`, `internal/platform/keenetic/`, `internal/core/diag/`)**:
  - Extended `network.site_to_site_subnets` entries with optional `allow_inbound` (`*bool`, defaults to `true` when omitted so existing configs work bidirectionally out of the box; opt out via `--no-inbound` in CLI or the `LAN ↔ VPN` / `LAN → VPN` toggle in WebUI).
  - **Keenetic (`native` & `userspace`)**: added a dedicated `filter/AMNIS_S2S_IN` chain linked from `AMNIS_FORWARD` (ahead of KeeneticOS `_NDM_SL_FORWARD` while keeping `Wireguard<N>` at `security-level public`) with strictly scoped `-i <vpnIface> -s <cidr> -o <anchorBridge> -j ACCEPT` rules, automatically reconciled on NDM `SIGUSR1` and verified by the `15s` drift watchdog and `amnis doctor [3/5]`.
  - **OpenWrt (`fw4`/`nftables`)**: added matching scoped inbound rules `iifname <vpnIface> ip saddr <cidr> oifname <anchorBridge> accept` to both `table inet amnis` (`forward`) and `table inet fw4` (`/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` + live handles).
- **System Tunnel Inspection via RCI Running Config (`cmd/amnis/platform_api.go`, `internal/platform/rci/models_running.go`, `internal/platform/api/`)**:
  - Enriched `ListSystemTunnels` by merging `GET /rci/show/rc/interface/<id>` with runtime `show/interface` status so router-managed tunnels (e.g. `Wireguard0`) expose description, endpoint, IP address, MTU, keepalive, and non-secret AmneziaWG 3.1+ `wireguard.asc` parameters (`Jc..H4`, `CPS I1–I5`, `HeaderProtection`/`DisableCookies` flags) even when offline, with a clear read-only banner in the UI inspector.
- **CLI & API Failover `--backup` Normalization (`internal/cli/vpn_failover.go`, `internal/platform/api/handlers_vpn_failover.go`)**:
  - Normalized `--backup` profile names via `ResolveStoredProfile` (matching unambiguous `.conf` suffixes) and failed fast when the specified backup profile does not exist in `vpn.Store`.

### Changed
- **WebUI VPN Page, Failover Card & Contextual Help Overhaul (`web/`, `86.1 KB gzip`)**:
  - Fixed `.grid-2` and `.grid-3` desktop CSS grid behavior (`repeat(2/3, minmax(0, 1fr))` above `720px`) so desktop forms never wrap into awkward 3+1 layouts.
  - Redesigned `VpnFailoverCard.svelte` with a live `Primary ● → Backup ○` chain badge, fixed 2+3 column rows (non-shifting backup selector with empty-store hint), explicit `Failback check (min)` input for `failback_interval_sec`, inline hints, dirty-state badge, and one-click **Save & Apply Now**.
  - Rebuilt `Vpn.svelte` into a 3-zone layout: **Active Tunnel Hero** (status, `Route 1 · Table 100`, traffic, Ping, linked Backup), **Profile Vault** (`PRIMARY`/`BACKUP`/`STANDBY`/`SYSTEM` badges, separate read-only `Inspect`, explicit `Set Primary` / `Set as Backup`, protected `Delete`, and collapsible `+ Import Profile` panel), and **Execution Mode & Cascade Relay** with one-click **Save & Apply Now**.
  - Added a zero-dependency `HelpTip.svelte` popover component and concise EN/RU contextual explanations across VPN, Lists, DNS Settings, Devices, and Site-to-Site.

---

## [1.2.11] - 2026-12-28

### Fixed
- **Event-Driven NDM `mangle` Reconcile (`SIGUSR1`), `15s` Drift Watchdog & Deterministic `CONNMARK` Ordering (`internal/platform/keenetic/hook.go`, `cmd/amnis/cmd_maintenance.go`, `internal/platform/netstack/`)**:
  - Updated `/opt/etc/ndm/netfilter.d/100-amnis-dns` (`table=mangle` and `table=filter`) to send `SIGUSR1` to the running `amnis` daemon whenever KeeneticOS NDM rewrites netfilter tables (such as 5–15 seconds after `Wireguard<N>` bring-up or WAN/PPPoE reconnects).
  - Added a debounced (`350ms`) `SIGUSR1` handler and a silent `15s` defense-in-depth drift watchdog in `cmd/amnis/cmd_maintenance.go` that immediately restore `AMNIS_MANGLE`, `AMNIS_S2S`, `AMNIS_DEVICES`, route IPSets, and `BlockQUIC` without log spam when rules are intact.
  - Flushed `AMNIS_MANGLE` before retry rebuilds and guaranteed `CONNMARK --save-mark` always stays at the tail of `AMNIS_MANGLE` after all `MARK` rules (even for single-route configs); wrapped `SetBlockQUIC` in `retryOnChainFlush`.
- **Strict `AMNIS_MANGLE` & `AMNIS_S2S` Verification in `amnis doctor [3/5]` (`internal/core/diag/doctor_firewall.go`)**:
  - Replaced the chain-existence-only `iptables -L AMNIS_MANGLE` check with full `iptables -S` validation verifying active `--match-set <ipset> ... -j MARK` rules, `PREROUTING -j AMNIS_MANGLE` jump, and populated `AMNIS_S2S` rules when Site-to-Site subnets are configured, eliminating false-positive `5/5` reports on NDM-flushed empty chains.

---

## [1.2.10] - 2026-12-28

### Fixed
- **KeeneticOS 5.2 Native `wireguard.asc` RCI Types, Nested Error Detection & Read-Back Verification (`internal/platform/rci/`, `internal/platform/keenetic/keeneticvpn/`)**:
  - Fixed `WGObfuscation` JSON marshaling to match KeeneticOS 5.2 `show/rc/interface` schema: `jc`, `jmin`, `jmax`, `s1`–`s4`, `random-trailers` (`0`|`1`), and `disable-cookies` (`0`|`1`) are now serialized as JSON integers (`*int`) rather than strings/booleans, and native `Wireguard<N>` interfaces are provisioned with `security-level: {"public": true}`.
  - Made `rci.InspectResponse` recursive across nested status arrays and error objects so RCI errors inside HTTP `200 OK` responses (e.g. `wireguard.asc`) are surfaced immediately instead of being silently swallowed.
  - Added post-`EnsureInterface` read-back verification via `GET /rci/show/rc/interface/<name>` in `NativeProvisioner.Provision`: if `HeaderProtectionKey` was not persisted into `wireguard.asc`, Amnis deletes the broken interface and fails fast with a recommendation to switch to `--backend userspace`.
- **NDM Flush Resilience Across `AMNIS_MANGLE`, `AMNIS_DEVICES`, and `AMNIS_S2S` (`internal/platform/netstack/`, `internal/platform/keenetic/hook.go`)**:
  - Extended `isMissingChainError` to match `iptables v1.4.21` (`Kernel 4.9`) `"Couldn't load target"` errors (`exit status 2`), shared `retryOnChainFlush` across `ApplyMangleRules`, `ApplySubnetRules` (`AMNIS_S2S`), and `ApplyDeviceRules` (`AMNIS_DEVICES`), and updated `100-amnis-dns` (`table=mangle`) to also recreate `AMNIS_S2S`.

---

## [1.2.9] - 2026-12-28

### Fixed
- **KeeneticOS 5.2 Native Startup NDM Flush Race (`internal/platform/netstack/`, `internal/platform/keenetic/hook.go`, `cmd/amnis/cmd_start.go`)**:
  - Made `iptablesManager.ApplyMangleRules` resilient to concurrent KeeneticOS NDM `mangle` table flushes triggered while creating `Wireguard<N>` via RCI: retries full `AMNIS_MANGLE` / `AMNIS_DEVICES` chain creation and rule installation when `iptables` returns `No chain/target/match`.
  - Updated `100-amnis-dns` (`table=mangle`) to recreate `AMNIS_DEVICES` alongside `AMNIS_MANGLE`, moved post-provision `AMNIS_S2S` / `BlockQUIC` / `AMNIS_DEVICES` application after `orchestrator.Start()`, and added `orchestrator.Stop()` rollback on startup failure.
- **Orphaned Native RCI Interface Sweep (`internal/platform/keenetic/keeneticvpn/native_sweep.go`, `cmd/amnis/cmd_helpers.go`)**:
  - Automatically sweeps unreferenced `Amnis-Native-VPN:*` RCI interfaces (`IsAmnisOwned`) during startup in `userspace` or multi-profile mode (e.g. after switching `native -> userspace`) without touching user-owned interfaces such as `Wireguard0`.
- **Accurate Tunnel Detection in `amnis status` & `amnis doctor` (`internal/core/diag/`, `internal/platform/tui/`, `cmd/amnis/`)**:
  - Unified `diag.DetectTunnelIfaceForConnection` across `amnis doctor`, `amnis status`, and `POST /api/v1/vpn/ping` with deterministic precedence: explicit config -> live PBR routing table default device (`ip route show table <id>`) -> authoritative Keenetic RCI `Amnis-Native-VPN:<id>` owner lookup -> safe fallback. Prevents reporting unrelated user tunnels (`Wireguard0` / `nwg0`) when an Amnis native tunnel (`Wireguard1` / `nwg1`) is configured or stopped.

---

## [1.2.8] - 2026-12-28

### Fixed
- **KeeneticOS 5.2 Native VPN Provisioning & Ownership (`internal/platform/keenetic/keeneticvpn/`, `cmd/amnis/`)**:
  - Fixed a startup crash on KeeneticOS 5.2 (`RCI error: invalid interface name format: "Amnis_"`, code `6553730`) when importing standard INI `.conf` profiles via `amnis vpn set` (`native` backend). `NativeProvisioner` now allocates/reuses valid `Wireguard<N>` RCI interface IDs tagged via `Description: "Amnis-Native-VPN:<id>"` (preserving router-owned user tunnels such as `Wireguard0`) and tears down only its own interface.
  - Added unified `keeneticvpn.IsAmnisOwned` across `Teardown`, `amnis uninstall`, `amnis vpn list`, and WebUI `ListSystemTunnels` (preventing Amnis-managed native interfaces from appearing as duplicate system tunnels).
  - Resolved the active VPN kernel interface (`nwg<N>` / `awg<N>`) **after** `orchestrator.Start()` so `100-amnis-dns` (`AMNIS_FORWARD`, `TCPMSS`) and `ConntrackAccountant` always bind to the real tunnel netdev on `native` tunnels.
  - Hardened `diag.DetectTunnelIface` (`internal/core/diag/iface.go`) to map `Wireguard<N> -> nwg<N>` and ignore bogus legacy `Amnis_*` strings during `amnis doctor` and `POST /api/v1/vpn/ping`.
- **CLI Flag/Profile Validation, Auto-Start & OpenWrt Parity (`cmd/amnis/`, `cmd/amnis-wrt/`, `internal/cli/`, `internal/platform/api/`)**:
  - Added `-h`/`--help` handling and unknown-flag rejection across `vpn set|apply|del|relay`, `dns del`, `route del`, and `ulm` subcommands so flags like `amnis vpn apply --help` can no longer corrupt `amnis.json`.
  - Validated `amnis vpn apply` and `PUT /api/v1/vpn/active` against `vpn.Store` (with unambiguous `.conf` auto-matching and available-profile error hints) or router system tunnels, added `--route N` support on Keenetic, and removed bogus `Amnis_<id>` interface writes.
  - Updated `amnis vpn set` / `apply` on Keenetic and OpenWrt to automatically start a stopped/crashed daemon (when installed and not `PAUSED`), and warned explicitly when other config commands run while the daemon is stopped.
  - Fixed OpenWrt `amnis vpn del` (`internal/cli/vpn_store.go`) to also prune the removed profile from `cfg.Connections` and reload the daemon.

### Changed
- **Native Mobile & PWA WebUI Redesign (`web/`, `78.9 KB gzip`)**:
  - Preserved the desktop layout (`> 860px`) unchanged while replacing the cramped wrapping topbar on mobile/PWA (`<= 860px`) with a single-row compact App Bar (`env(safe-area-inset-top)`, active section title, live VPN status indicator) and a native fixed **Bottom Tab Bar** (`env(safe-area-inset-bottom)`, 6 tabs with active pill highlight).
  - Converted confirm modals into a mobile **Bottom Sheet** (`Overlays.svelte`), positioned toasts above the tab bar, synced `<meta name="theme-color">` with manual dark/light toggles, set `16px` input typography on mobile to prevent iOS Safari auto-zoom, adopted `100dvh` and `overscroll-behavior-y: contain`, and bumped Service Worker cache to `amnis-shell-v3`.
- **Unified Brand Visuals (`assets/`, `docs/public/`, `README*.md`, `docs/.vitepress/config.mts`)**:
  - Updated all repository SVG logos, light/dark marks, README/org hero banners, VitePress icons, and WebUI preview headers to the new `A2` hexagonal-valve 3-pipe visual identity with up-to-date Keenetic & OpenWrt + PWA messaging.

---

## [1.2.7] - 2026-12-27

### Changed
- **WebUI Crisp 2D Vector Favicon & Header Mark + Hero Login Icon (`web/`)**:
  - Replaced `web/public/favicon.svg` and `< 48px` `LogoMark.svelte` renders (topbar `30px`) with a crisp 2D hexagonal-valve 3-pipe vector mark for razor-sharp 1080p/16px browser-tab legibility, while retaining the detailed `A3+` raster icon (`/icon-192.png`) at `>= 48px`.
  - Moved the login brand mark (`Login.svelte`) into a centered `112px` hero block above the authentication card and bumped the loading splash mark (`App.svelte`) to `72px` (`77.6 KB gzip` SPA bundle).
  - Bumped Service Worker cache to `amnis-shell-v2` (`web/public/sw.js`) and added `?v=2` query busting to `<link rel="icon">` tags (`web/index.html`) so browsers immediately refresh the cached tab favicon.

---

## [1.2.6] - 2026-12-27

### Changed
- **WebUI Brand Icon Alignment (`web/src/components/LogoMark.svelte`, `web/src/App.svelte`, `web/src/pages/Login.svelte`)**: Updated the in-app `LogoMark` across the WebUI header, loading splash, login card (`56px`), and setup wizard (`74px`) to render the unified Amnis app icon (`/icon-192.png`) matching the PWA icon and browser favicon (`77.3 KB gzip` SPA bundle).

---

## [1.2.5] - 2026-12-27

Installable WebUI PWA and native OpenWrt LuCI Launcher (`Services -> Amnis`) release.

### Added
- **Installable WebUI PWA (`web/public/`, `web/`, `internal/platform/webui/`)**:
  - Added a complete Web App Manifest (`manifest.webmanifest`), custom router-optimized 8-bit PNG & SVG app icons (`favicon-32.png`, `favicon.svg`, `apple-touch-icon.png`, `icon-192.png`, `icon-512.png`, `icon-maskable-512.png`), and a Zero-Trust App Shell Service Worker (`sw.js`) that caches static `/assets/*` and icons while keeping `/api/*` strictly `NetworkOnly` (`77.5 KB gzip` SPA bundle).
  - Updated `internal/platform/webui/embed.go` with explicit MIME types and `Cache-Control` headers for `.webmanifest`, `.png`, and `.svg` assets (`TestSetAssetHeaders_PWAMimeAndCache`).
- **Native OpenWrt LuCI Launcher (`internal/platform/openwrt/luci*`, `cmd/amnis-wrt/`, `scripts/build-openwrt-ipk.sh`)**:
  - Added a declarative zero-Lua `Services -> Amnis` LuCI view (`luci-app-amnis.json`, `luci-app-amnis.acl.json`, `amnis.view.js`, `~4 KB`) showing `procd` status/PID, Start/Restart/Stop controls, and an **Open Amnis WebUI** button (`noopener,noreferrer`, no `iframe` — preserving `X-Frame-Options: DENY` and preventing HTTPS/HTTP mixed content).
  - Enforced a minimal Zero-Trust `rpcd` ACL granting `ubus` access only to `service.list`, `rc.list`, `rc.init` and `file.read` strictly on `/var/run/amnis-webui.port` (no access to `/etc/amnis/amnis.json`).
  - Automatically synced on LuCI-equipped OpenWrt routers (safe no-op on headless OpenWrt), packaged into OpenWrt `.ipk` builds with LuCI index cache invalidation, and removed cleanly on `amnis uninstall`.

---

## [1.2.4] - 2026-12-27

Bugfix, ULM conflict-priority, VPN latency diagnostics, and engineering standards alignment release.

### Added
- **AmneziaWG 3.1+ `PersistentKeepalive` Ranges (`pkg/parsers/`, `internal/core/vpn/`, `internal/platform/api/`, `web/`)**: Added full support for randomized keepalive ranges (e.g. `PersistentKeepalive = 25-35`) and inline `#`/`;` comments in AWG 3.1+ `.conf` profiles. Forwards full `min-max` ranges to `amneziawg-go` UAPI (`persistent_keepalive_interval=25-35`), maps the safe lower bound (`min`) to KeeneticOS 5.2 RCI `keepalive-interval`, handles range responses in UAPI handshake probing, and displays `keepalive_range` in the WebUI VPN inspector.
- **Active VPN Tunnel Latency Test (`internal/core/diag/latency.go`, `POST /api/v1/vpn/ping`, `web/src/pages/Vpn.svelte`)**: Added a **Test Ping (VPN)** button to the active tunnel card in WebUI measuring parallel TCP RTT via `SO_BINDTODEVICE` strictly over the active VPN interface (`awg0`/`nwg0`) to fixed popular targets (`Cloudflare 1.1.1.1:443`, `Google 8.8.8.8:443`, `YouTube youtube.com:443`) alongside Cloudflare trace exit IP/geo metadata (`loc`, `colo`).

### Fixed
- **Live DNS Inspector "Direct" Bypass & Instant IPSet Sync (`internal/platform/api/handlers_ulm*.go`, `web/src/pages/DnsInspector.svelte`)**:
  - Added both root (`.root`) and exact-subdomain bypass actions for `HIT` rows in Live DNS Inspector with immediate visual row status updates.
  - Automatically removes conflicting entries from the opposite custom list (`custom-local` ↔ `custom-bypass`) when toggling via `POST /api/v1/ulm/custom`.
  - Immediately deletes resolved IPs from active `amnis_unlock*` IPSet/nftables sets on bypass (and injects them on unlock) so traffic switches without waiting for client DNS TTL expiry.
- **ULM Conflict Resolution, Sanity Check & Fast Local Reload (`internal/core/ulm/`, `internal/core/dns/`)**:
  - Introduced two-tier Radix matching (`PriorityCustom > PriorityNormal`) so user custom rules (`custom-bypass` / `custom-local`) override deeper subdomains in built-in/external lists while preserving narrower custom-to-custom overrides, and ancestor normal bypass lists protect their subdomains from normal unlock lists.
  - Restricted the list-shrink sanity check to remote `http(s)://` providers so local custom/user lists can be reduced or emptied cleanly without reverting to shadow cache.
  - Added fast cache-backed `Coordinator.ReloadLocal` (used by WebUI list/custom actions instead of blocking 10s remote `RefreshAll`), shadow-cache cleanup on `user-*` list deletion, L3 bypass IP guard in DNS `processResponse`, and ancestor/subdomain conflict checks in `catalog.ValidateCatalog`.

### Changed
- **Engineering & Supply-Chain Hardening**: Upgraded `.golangci.yml` with `depguard`, `gosec`, `sloglint`, `fatcontext`, and `modernize` (`0 issues`); upgraded `lefthook.yml` to 3 stages (`pre-commit`, `commit-msg`, `pre-push`); expanded `Taskfile.yml` with `ci`, `fmt:check`, `mod:check`, `lint:scripts`, `lint:granularity`, `vuln`, `build:cross`, `smoke`, and `release:check`; added `.editorconfig`, `scripts/check-granularity.sh`, and `scripts/smoke-binary.sh`; pinned all GitHub Actions across `.github/workflows/*.yml` to 40-char commit SHAs; trimmed all non-test Go files to `<= 250` lines; replaced `time.Sleep` waits in telemetry tests with deterministic synchronization; aligned repository support/issue routing links.

---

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
