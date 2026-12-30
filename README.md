<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img alt="Amnis — Policy-Based VPN Routing &amp; AmneziaWG 3.1+ Engine for Keenetic &amp; OpenWrt Routers" src="assets/banner-light.svg" width="100%">
</picture>

<p>
  <strong>English</strong> · <a href="README.ru.md">Русский</a>
</p>

<p>
  <a href="https://github.com/AmnisProject/amnis/releases"><img src="https://img.shields.io/github/v/release/AmnisProject/amnis?style=flat-square&color=b85a0a&label=release" alt="Release"></a>
  <a href="https://github.com/AmnisProject/amnis/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/AmnisProject/amnis/ci.yml?style=flat-square&color=0f6d63&label=ci" alt="CI Status"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%7C%20Tailscale%20Go-1f2229?style=flat-square&logo=go&logoColor=fbb26a" alt="Go 1.27.5"></a>
  <a href="docs/how-to/openwrt-setup.md"><img src="https://img.shields.io/badge/platforms-Keenetic%20%7C%20OpenWrt%2023.05%2B-1f2229?style=flat-square&logo=openwrt&logoColor=2dd4bf" alt="Platforms"></a>
  <a href="docs/reference/mips-compatibility-standard.md"><img src="https://img.shields.io/badge/targets-MIPSle%20%7C%20ARMv7%20%7C%20ARM64%20%7C%20AMD64-1f2229?style=flat-square&logo=linux&logoColor=2dd4bf" alt="Targets"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--only-c2410c?style=flat-square" alt="AGPL-3.0-only License"></a>
</p>

<p>
  <a href="#quick-start">Quick Start</a> ·
  <a href="#interface-preview">CLI &amp; WebUI</a> ·
  <a href="#why-amnis">Features</a> ·
  <a href="#architecture">Architecture</a> ·
  <a href="#hardware-compatibility--benchmarks">Benchmarks</a> ·
  <a href="#cli-reference">CLI</a> ·
  <a href="https://amnisproject.github.io/amnis">Documentation</a>
</p>

</div>

---

## Quick Start

### Keenetic (Entware · `mipsel-3.4` / `aarch64-3.10`)

Connect over Entware SSH (default port `222` — [Entware setup guide for USB / internal flash](https://amnisproject.github.io/amnis/how-to/entware-setup)) and run the fail-closed installer (or `opkg install amnis_<ver>_<arch>.ipk`):

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
amnis setup
```

### OpenWrt (`23.05` / `24.10` / `25.12+` · `fw4` / `nftables` · `x86_64` / `arm64` / `armv7` / `mipsel`)

Connect over SSH (`ssh root@192.168.1.1`) and run the OpenWrt installer (works with both **`opkg`** and **`apk`**; full guide: [OpenWrt Installation & Setup](https://amnisproject.github.io/amnis/how-to/openwrt-setup)):

```sh
wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
amnis setup
```

`amnis setup` launches the Dual Setup Wizard (`[1] Native ANSI CLI` or `[2] LAN Web-UI + QR`, or headless `--preset`).

<details>
<summary><b>Headless Provisioning (<code>preset.json</code>) &amp; SHA-256 Verification</b></summary>

```sh
# Keenetic (Entware):
amnis setup --preset /opt/etc/amnis/preset.json
sha256sum -c checksums-arm64.txt --ignore-missing

# OpenWrt (fw4 / nftables):
amnis setup --preset /etc/amnis/preset.json
sha256sum -c checksums-openwrt.txt --ignore-missing
```

```json
{
  "bridge": "br0",
  "vpn_profile": "/opt/etc/amnis/vpn/awg31.conf",
  "ulm_providers": ["amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": ""
}
```
*(On OpenWrt, use `"bridge": "br-lan"`, `"vpn_profile": "/etc/amnis/vpn/awg31.conf"`, and `"local_dns_upstream": "127.0.0.1:53"`.)*
</details>

---

## Interface Preview

### Native ANSI CLI (`amnis status`, `amnis doctor`, `amnis probe --trace`)

<img src="assets/cli-preview.svg" alt="Amnis CLI status, doctor and probe preview" width="100%">

### Unified Opt-In Embedded Svelte 5 WebUI (`93.1 KB` gzip · Installable PWA · Mobile Bottom Bar · Dark/Light/Auto · EN + RU · Disabled by Default)

<img src="assets/webui-desktop.png" alt="Amnis Embedded Svelte 5 WebUI Desktop Dashboard: symmetrical 24h VPN Traffic and DNS Latency cards, Router Resources" width="100%">

<p align="center">
  <img src="assets/webui-mobile-dashboard.png" alt="Amnis Mobile PWA Dashboard with Bottom Tab Bar" width="44%">&nbsp;&nbsp;&nbsp;&nbsp;<img src="assets/webui-mobile-dns.png" alt="Amnis Mobile PWA Live DNS Inspector with 1-click routing" width="44%">
</p>

---

## Why Amnis?

- **Multi-Platform Monorepo (`cmd/amnis` + `cmd/amnis-wrt`)** — **88.1% shared Go code** across **Keenetic (Entware)** and **OpenWrt `23.05`/`24.10`/`25.12+` (`fw4`/`nftables`)** with AST-enforced compile-time isolation (`TestPlatformIsolation`) so neither binary ever pulls in the other platform's adapter.
- **Strict AmneziaWG 3.1+ Mode A, Cascade Relay & HA Failover** — Rejects legacy WireGuard and AWG `< 3.1` (`1.0`/`1.5`/`2.0`). Supports native KeeneticOS 5.2+ kernel tunnels (`nwg0`), router-owned system tunnels (`SystemProvisioner` with RCI Relay & `orig_endpoint` rollback), and bundled `amneziawg-go` (`awg0` + handshake watchdog) on Keenetic 4.x–5.1 and OpenWrt, plus active-standby HA Failover (`amnis failover`).
- **Embedded-First Footprint (No USB Required)** — Single static Go `1.27.5` binary (`Tailscale Go 1.27.5` on MIPSle softfloat for Kernel 4.9). Consumes `~12–19 MB VmRSS` and `<2 MB` Go heap while preserving MediaTek PPE/HWNAT offload on Keenetic and `fw4` `flow_offloading=1` on OpenWrt.
- **ULM 2.0, Built-in RFC 8484 Go DoH & Synchronous DNS Micro-Proxy (`:9753`)** — Intercepts UDP+TCP `:53` (NDM hook on Keenetic / anti-blackhole `table inet amnis` on OpenWrt), resolves via Built-in Go DoH + corporate Split-DNS zones, matches in a lazy Radix Tree (`MatchWithSource`), and synchronously injects `A` records + L3 IPv4 CIDRs into kernel sets. Includes **13 curated lists** (with `amnis-ru-bypass`), external lists (`v2fly`/`dnsmasq`/Clash/GitHub `blob→raw`), and a SHA-256 OTA list feed.
- **Multi-Profile PBR (`1..16`), Site-to-Site, Per-Device Policies & `BlockQUIC`** — Up to 16 routing tables (`100..115`, 8-bit `CONNMARK 0x64..0x73/0xff` preserving upper 24 bits for `mwan3`/`SQM`), Site-to-Site RFC1918 routes, RCI / `ubus`+DHCP host discovery, per-MAC `Split`/`Full VPN`/`Direct` policies (`xt_mac` or native `nftables` `ether saddr`), FastNAT-safe `nf_conntrack` VPN accounting, VPN-scoped `BlockQUIC` (`UDP/443`), and optional Keenetic **Split Wi-Fi (`br2`)**.
- **Unified Opt-In Embedded WebUI (PWA), OpenWrt LuCI Launcher & Zero-Drift Rollback** — Platform-aware `93.1 KB` gzip Svelte 5 PWA (`br0:9780` / `br-lan:9780`, installable home-screen icon + native mobile Bottom Tab Bar & Bottom Sheet confirm + Zero-Trust App Shell Service Worker, `bcrypt` + CSRF, Live SSE DNS Inspector with 1-click root/exact unlock & bypass + instant IPSet sync, active VPN tunnel latency test, 1-click OTA updates, QR setup wizard; **off by default**). On LuCI-equipped OpenWrt routers, automatically registers a lightweight zero-Lua **`Services → Amnis`** launcher. Fail-closed SHA-256 OTA with `.bak` rollback and clean `amnis uninstall --full`.

---

## Architecture

```mermaid
flowchart TB
    subgraph LAN["LAN Clients (Keenetic br0/br2 · OpenWrt br-lan)"]
        DEV["Per-Device MAC Policies (xt_mac / nft ether saddr)\nSplit | Full VPN (route_id 1..16) | Direct Only"]
    end

    subgraph DAEMON["Shared Amnis Core (cmd/amnis · cmd/amnis-wrt · 88% shared Go)"]
        DNS["DNS Micro-Proxy (:9753)\nBuilt-in RFC 8484 DoH + Split-DNS + AAAA Filter + ULM 2.0 Radix Tree"]
        ULM["ULM 2.0 Engine\n13 Curated Lists + Custom/External + Bypass (route 0) + L3 CIDRs"]
        WEB["Unified Control API & Svelte 5 PWA\nLAN :9780 (OFF by default · 93.1 KB gzip)"]
        WD["Watchdog, HA Failover & Conntrack Accounting\nSelf-Heal Reconcile + 5s nf_conntrack + awg0 UAPI Check"]
    end

    subgraph KERNEL["Platform Data Plane & Shared 16-Table PBR"]
        KEEN["Keenetic: NDM Hook + Netlink ipset (hash:net)\n+ iptables AMNIS_MANGLE / AMNIS_QUIC"]
        OWRT["OpenWrt: Isolated table inet amnis (atomic nft -f -)\n+ fw4 flow_offloading Hook + 8-bit ct mark (& 0xff)"]
        PBR["ip rule priority 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Egress Planes"]
        LOCAL["Main LAN (RFC1918 Bypass)\nNAS / Printers / mDNS"]
        AWG["AmneziaWG 3.1+ Mode A\nnwg0 (Keenetic 5.2+) / awg0 (amneziawg-go) + Relay / S2S"]
        WAN["ISP Direct WAN\nKeenetic PPE/HWNAT · OpenWrt fw4 flow_offloading"]
    end

    DEV -->|"UDP/TCP :53"| DNS
    DNS -.->|"Sync Inject (<=200ms)"| KEEN
    DNS -.->|"Sync Inject (<=200ms)"| OWRT
    ULM -.->|"Boot / Refresh CIDRs"| KEEN
    ULM -.->|"Boot / Refresh CIDRs"| OWRT
    WEB -.->|"Hot-Apply / SSE"| DNS
    WD -.->|"Self-Heal"| KEEN
    WD -.->|"Self-Heal"| OWRT
    DEV -->|"Packets"| KEEN
    DEV -->|"Packets"| OWRT
    KEEN -->|"RFC1918"| LOCAL
    OWRT -->|"RFC1918"| LOCAL
    KEEN -->|"Marked"| PBR
    OWRT -->|"Marked"| PBR
    PBR --> AWG
    KEEN -->|"Unmarked / Bypass"| WAN
    OWRT -->|"Unmarked / Bypass"| WAN
```

---

## Hardware Compatibility & Benchmarks

### Keenetic (Entware · Kernel 4.9+)

| Router Model | SoC / Arch | KeeneticOS | Tunnel Path | RAM / Heap | Verified Soak |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Giga (`KN-1011`)** | MT7621A (`mipsle` softfloat) | `4.3.x` – `5.1.10` | `awg0` (`amneziawg-go` 3.1+) | `~15 MB` / `<1 MB` | **66h zero-leak**, cold-boot UP in `927 ms`, ~30–50 Mbps |
| **Giga (`KN-1012`)** | MT7981B (`arm64` Filogic 820) | `4.x` – `5.2+` | `awg0` / `nwg0` | `~18 MB` / `<1.5 MB` | Reference target (`hwnat`/`ppe`/`wed`), ~200–400 Mbps |
| **Ultra (`KN-1811`)** | MT7986 (`arm64` Filogic 830) | `5.2 Beta+` | `nwg0` (native kernel) | `18.0–19.1 MB` / `1.3 MB` | **60h soak (`207.3 GB` RX)**, `xt_mac`, `v1.2.0` `doctor` 5/5 |

### OpenWrt (`fw4` / `nftables` · `x86_64` / `arm64` / `armv7` / `mipsel`)

| OpenWrt Release | Kernel / `nftables` | Package Manager | RAM Budget | Measured `VmRSS` | Verified E2E & OTA |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **OpenWrt `23.05.5`** | `5.15.167` / `nft v1.0.8` | `opkg` (`.ipk` / script) | `128 MB` | `14.6–15.0 MB` | **10/10 E2E PASS**, `flow_offloading=1`, `doctor` 5/5 |
| **OpenWrt `24.10.8`** | `6.6.144` / `nft v1.1.1` | `opkg` (`.ipk` / script) | `128 MB` | `15.3–16.0 MB` | **10/10 E2E PASS**, live SHA-256 OTA upgrade, `doctor` 5/5 |
| **OpenWrt `25.12.6`** | `6.12.112` / `nft v1.1.6` | `apk` (installer script) | `128 MB` | `11.9–15.9 MB` | **10/10 E2E PASS**, cold `procd` reboot, `doctor` 5/5 |

> [!TIP]
> Any Keenetic / Netcraze router with **Entware** (`mipsel-3.4` or `aarch64-3.10`) or **OpenWrt `23.05+` (`fw4`/`nftables`)** router with ≥ 128 MB RAM and ≥ 32 MB free flash is supported. See [OpenWrt Setup Guide](docs/how-to/openwrt-setup.md), [Hardware Profiles](docs/research/hardware-profiles.md), and [MIPS Compatibility Standard](docs/reference/mips-compatibility-standard.md).

---

## Design Philosophy & Scope

Amnis is engineered around a single principle: **a router daemon should behave like firmware, not a desktop stack.**

### When Amnis Fits Best

- **Internal Flash & Tight RAM Budgets** — Selective routing and tunnel management in one static Go binary (`~12–19 MB VmRSS`) without USB drives or extra proxy cores.
- **Full-Speed Direct WAN** — Non-VPN traffic stays untouched on MediaTek PPE/HWNAT (Keenetic) or `fw4` `flow_offloading=1` (OpenWrt) while matched domains, CIDRs, or MAC devices route through AmneziaWG 3.1+.
- **Native Platform Integration** — Keenetic HTTP RCI (`127.0.0.1:79`) + NDM hooks on KeeneticOS, and isolated atomic `table inet amnis` + `procd` + `ubus` on OpenWrt — zero clobbering of system firewall rules.
- **Zero-Overhead Optional UI** — Fast CLI, `--json` automation, and logfmt logs by default (`0` open UI ports), with an embedded LAN-only WebUI ready on demand (`amnis webui enable`).

### Design Trade-offs & Non-Goals

- **KeeneticOS (Entware) & OpenWrt `23.05+` (`fw4`) Only** — Legacy OpenWrt `fw3`/`iptables` (≤ `21.02`) and generic desktop Linux distributions are outside scope.
- **Strict AmneziaWG 3.1+ Mode A Transport** — Legacy WireGuard, AWG `< 3.1`, Xray/VLESS, and Shadowsocks are intentionally excluded.
- **MIPSle CPU Crypto Ceiling** — On MT7621 (`KN-1011` / `mipsel_24kc`), ChaCha20-Poly1305 throughput is CPU-bound (~30–50 Mbps tunneled); Direct WAN remains at full line rate.
- **Zero Telemetry** — Amnis never phones home or sends analytics.

---

## CLI Reference

| Command | Purpose |
| :--- | :--- |
| `amnis setup [--cli\|--webui\|--preset file]` | Dual Setup Wizard (`CLI` or `Web-UI` + QR) or headless JSON preset. |
| `amnis status [-w\|--watch] [--json]` | Live health report (`nwg0`/`awg0`, multi-profile PBR, DNS, IPSet/`nft`, `VmRSS`, RX/TX). |
| `amnis doctor [--json]` | Streaming 5-stage live end-to-end self-diagnostics with remediation hints. |
| `amnis probe [--trace <domain>] [--json]` | Router hardware inventory or live DNS → IPSet/`nft` → PBR trace. |
| `amnis devices [list\|set\|reset] [--json]` | Discover LAN clients (`RCI` or `ubus`/DHCP) and set per-MAC policies (`split`/`full`/`direct`). |
| `amnis webui [status\|enable\|disable\|passwd]` | Manage optional LAN WebUI (`br0:9780` / `br-lan:9780`), QR link, and hidden-echo password reset. |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay]` | Manage AmneziaWG 3.1+ profiles (`inspect`, `--backend`, `--json`) and Cascade Relay. |
| `amnis route [list\|add\|del]` | Manage Site-to-Site RFC1918 subnet routes over a VPN profile. |
| `amnis failover [status\|enable\|disable\|set\|switch]` | Configure active-standby VPN HA Failover health checks and manual switching. |
| `amnis ulm [catalog\|list\|add-list\|add-domain\|sync\|update]` | Manage 13 curated lists, custom/external lists (`--bypass`, GitHub URL), domains/CIDRs, and SHA-256 OTA feed. |
| `amnis dns [list\|add\|del\|doh\|doh-builtin\|quic\|zone]` | Manage DoH upstreams, Built-in Go DoH, Split-DNS zones, `ForceDoH`, and VPN `BlockQUIC` (`UDP/443`). |
| `amnis start \| stop \| restart \| pause \| resume` | Manage foreground daemon or background service (`S96amnis` on Keenetic / `procd` on OpenWrt). |
| `amnis logs [-q\|--queries] [-r\|--resources] [--level]` | Tail operational logfmt logs (filterable by level), DNS query stream, or resource heartbeats. |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | Fail-closed SHA-256 OTA upgrade with smoke-check and `.bak` rollback. |
| `amnis collect [-o <file.tar.gz>]` | Generate a sanitized diagnostic archive (`[REDACTED]`). |
| `amnis uninstall [--full] [--yes]` | Safe confirmed cleanup and (`--full`) zero-drift router restoration. |

---

## Documentation, Development & License

- **Documentation Site**: [amnisproject.github.io/amnis](https://amnisproject.github.io/amnis) · **Diátaxis Hub**: [`docs/index.md`](docs/index.md)
- **Key Guides & Specs**: [Keenetic Setup](docs/how-to/installation-and-setup.md) · [OpenWrt Setup](docs/how-to/openwrt-setup.md) · [Architecture](docs/explanation/amnis-architecture.md) · [ADR-0001 (OpenWrt)](docs/adr/0001-openwrt-monorepo-target.md) · [CLI & Config](docs/reference/cli-and-config-spec.md) · [OpenWrt PVE Lab](docs/how-to/openwrt-pve-validation-lab.md)
- **Community & Governance**: [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md) · [Security Policy](SECURITY.md) · [Code of Conduct](CODE_OF_CONDUCT.md) · [Roadmap](docs/roadmap.md)

```bash
task lint            # golangci-lint v2
task test            # go test -race ./... (including AST DIP, platform isolation & MIPS alignment guards)
task build:wrt       # Compile cmd/amnis-wrt OpenWrt target
task web:build       # svelte-check + Vite 6 unified embedded SPA build
task lists:lint      # Validate lists/catalog.yaml, CIDR validity & IPSet budgets
task docs:build      # VitePress static documentation build
task secrets:verify  # SOPS AES256_GCM headers + Gitleaks scan
```

Released under the **GNU Affero General Public License v3.0 (`AGPL-3.0-only`)**. See [LICENSE](LICENSE).
