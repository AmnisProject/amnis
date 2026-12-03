<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img alt="Amnis — Policy-Based VPN Routing &amp; AmneziaWG 3.1+ Engine for Keenetic Routers" src="assets/banner-light.svg" width="100%">
</picture>

<p>
  <strong>English</strong> · <a href="README.ru.md">Русский</a>
</p>

<p>
  <a href="https://github.com/AmnisProject/amnis/releases"><img src="https://img.shields.io/github/v/release/AmnisProject/amnis?style=flat-square&color=b85a0a&label=release" alt="Release"></a>
  <a href="https://github.com/AmnisProject/amnis/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/AmnisProject/amnis/ci.yml?style=flat-square&color=0f6d63&label=ci" alt="CI Status"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.4%20%7C%20Tailscale%20Go-1f2229?style=flat-square&logo=go&logoColor=fbb26a" alt="Go 1.27.4"></a>
  <a href="docs/reference/mips-compatibility-standard.md"><img src="https://img.shields.io/badge/targets-MIPSle%20%7C%20ARM64%20%7C%20AMD64-1f2229?style=flat-square&logo=linux&logoColor=2dd4bf" alt="Targets"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-0f6d63?style=flat-square" alt="MIT License"></a>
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

Connect to your Keenetic router over Entware SSH (default port `222` — [Entware setup guide for USB / internal flash, ARM64 & MIPSle](https://amnisproject.github.io/amnis/how-to/entware-setup)) and run the fail-closed installer:

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
```

Or install directly from an Entware `.ipk` release asset (`mipsel-3.4` / `aarch64-3.10`):

```sh
opkg install amnis_<version>_aarch64-3.10.ipk
```

Launch the Dual Setup Wizard (`[1] Native ANSI CLI` or `[2] LAN Web-UI + QR`, or headless `--preset`):

```sh
amnis setup
```

<details>
<summary><b>Headless Provisioning (<code>preset.json</code>) &amp; SHA-256 Verification</b></summary>

```sh
amnis setup --preset /opt/etc/amnis/preset.json
sha256sum -c checksums-arm64.txt --ignore-missing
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
</details>

---

## Interface Preview

### Native ANSI CLI (`amnis status`, `amnis doctor`, `amnis probe --trace`)

<img src="assets/cli-preview.svg" alt="Amnis CLI status, doctor and probe preview" width="100%">

### Opt-In Embedded Svelte 5 WebUI (`72 KB` gzip · Dark/Light/Auto · EN + RU · Disabled by Default)

<img src="assets/webui-preview.svg" alt="Amnis Embedded Svelte 5 WebUI Dashboard and Live DNS Inspector preview" width="100%">

---

## Why Amnis?

- **Strict AmneziaWG 3.1+ Mode A & Cascade Relay** — Rejects legacy WireGuard and AWG `< 3.1` (`1.0`/`1.5`/`2.0`). Supports native KeeneticOS 5.2+ kernel tunnels (`nwg0`), router-owned system tunnels (`SystemProvisioner` with RCI Relay & `orig_endpoint` rollback), and supervised `amneziawg-go` (`awg0` + handshake watchdog) on 4.x–5.1, with selectable `--backend` and secret-free `vpn inspect`.
- **Embedded-First Footprint (No USB Required)** — Single static Go `1.27.4` binary (`Tailscale Go 1.27.4` on MIPSle softfloat for Kernel 4.9). Consumes `~15–19 MB VmRSS` and `<2 MB` Go heap while keeping Direct WAN on MediaTek PPE/HWNAT hardware offload.
- **ULM 2.0 & Synchronous DNS Micro-Proxy (`:9753`)** — Intercepts UDP+TCP `:53` via NDM netfilter hook, matches domains in a lazy Radix Tree (`MatchWithSource`), and injects `A` records + L3 IPv4 CIDRs synchronously into kernel `hash:net` IPSets (`vishvananda/netlink`). Includes **13 curated lists** (with `amnis-ru-bypass`), custom/external lists (`v2fly`/`dnsmasq`/Clash/GitHub `blob→raw`, category tags, SSRF-safe preview), and a SHA-256 OTA list feed.
- **Multi-Profile PBR (`1..16`), Per-Device Policies & `BlockQUIC`** — Up to 16 routing tables (`100..115`, `CONNMARK 0x64..0x73/0xff`), RCI hotspot discovery, per-MAC `Split` / `Full VPN` / `Direct` policies (`xt_mac` + IPSet fallback), FastNAT-safe `/proc/net/nf_conntrack` VPN RX/TX accounting (`AMNIS_ACCT` fallback), VPN-scoped `AMNIS_QUIC` (`UDP/443` reject for SmartTube/AndroidTV), and optional **Split Wi-Fi (`br2`)**.
- **Opt-In Embedded WebUI & Dual Wizard** — `72 KB` gzip Svelte 5 SPA (`br0:9780`, `bcrypt` + CSRF, Live SSE DNS Inspector with hover-pause & root-domain 1-click fix, auto-save lists, Top VPN Consumers, async service controls, 1-click OTA updates, Dark/Light/Auto, EN/RU, mobile-ready). **Off by default** (`0` open ports, `0` extra RAM).
- **Zero-Leak Hardening & Reversible Lifecycle** — Strips WAN ISP DNS, enforces DoH, suppresses `AAAA`/IPv6 leaks, upgrades via fail-closed SHA-256 OTA with `.bak` rollback, and restores the pre-install router snapshot on `amnis uninstall --full`.

---

## Architecture

```mermaid
flowchart TB
    subgraph LAN["Client Scope (br0 Main LAN or br2 Split Wi-Fi)"]
        DEV["LAN Devices · AMNIS_DEVICES (xt_mac / IPSet)\nSplit | Full VPN (route_id 1..16) | Direct Only"]
    end

    subgraph DAEMON["Amnis Daemon (/opt/sbin/amnis · single Go binary)"]
        DNAT["NDM Hook 100-amnis-dns\nUDP/TCP :53 -> 127.0.0.1:9753"]
        DNS["DNS Micro-Proxy (:9753)\nAAAA Filter + ULM 2.0 Radix Tree + IP->MAC"]
        ULM["ULM 2.0 Engine\n13 Built-in Lists + Custom/External + Bypass (route 0) + L3 CIDRs"]
        WEB["Optional Control API & Svelte 5 SPA\nbr0:9780 (OFF by default · 72 KB gzip)"]
        WD["Watchdog, Conntrack Accounting & Self-Healer\n60s Netfilter Reconcile + 5s nf_conntrack + awg0 UAPI Check"]
    end

    subgraph KERNEL["Linux Kernel 4.9 Netfilter & PBR"]
        IPSET[("ipset: amnis_unlock[_N]\nhash:net · Direct Netlink")]
        MANGLE["iptables AMNIS_MANGLE + AMNIS_QUIC\n1. RFC1918 / Multicast -> RETURN\n2. Device Policy / IPSet -> CONNMARK 0x64..0x73"]
        PBR["ip rule priority 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Egress Planes"]
        LOCAL["Main LAN (br0)\nNAS / Printers / mDNS"]
        AWG["AmneziaWG 3.1+ Mode A\nnwg0 (Kernel) / awg0 (UAPI) + Optional Relay"]
        WAN["ISP Direct WAN\nHardware PPE / HWNAT Offloaded"]
    end

    DEV -->|"DNS"| DNAT --> DNS
    DNS -.->|"Sync Inject (<=200ms)"| IPSET
    ULM -.->|"Boot / Refresh CIDRs"| IPSET
    WEB -.->|"Hot-Apply / SSE"| DNS
    WD -.->|"Self-Heal"| MANGLE
    DEV -->|"Packets"| MANGLE
    IPSET -.-> MANGLE
    MANGLE -->|"RFC1918"| LOCAL
    MANGLE -->|"Marked"| PBR --> AWG
    MANGLE -->|"Unmarked / Bypass"| WAN
```

---

## Hardware Compatibility & Benchmarks

| Router Model | SoC / Arch | KeeneticOS | Tunnel Path | RAM / Heap | Verified Soak |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Giga (`KN-1011`)** | MT7621A (`mipsle` softfloat) | `4.3.x` – `5.1.10` | `awg0` (`amneziawg-go` 3.1+) | `~15 MB` / `<1 MB` | **66h zero-leak**, cold-boot UP in `927 ms`, ~30–50 Mbps |
| **Giga (`KN-1012`)** | MT7981B (`arm64` Filogic 820) | `4.x` – `5.2+` | `awg0` / `nwg0` | `~18 MB` / `<1.5 MB` | Reference target (`hwnat`/`ppe`/`wed`), ~200–400 Mbps |
| **Ultra (`KN-1811`)** | MT7986 (`arm64` Filogic 830) | `5.2 Beta+` | `nwg0` (native kernel) | `18.0 MB` / `1.3 MB` | **60h soak (`207.3 GB` RX)**, `xt_mac`, `doctor` 5/5 |

> [!TIP]
> Any Keenetic / Netcraze router with **Entware** (`mipsel-3.4` or `aarch64-3.10`) and Linux Kernel 4.9+ is supported. See [Hardware Profiles](docs/research/hardware-profiles.md) and [MIPS Compatibility Standard](docs/reference/mips-compatibility-standard.md).

---

## Design Philosophy & Scope

Amnis is engineered around a single principle: **a router daemon should behave like firmware, not a desktop stack.**

### When Amnis Fits Best

- **Internal Flash & Tight RAM Budgets** — Selective routing and tunnel management in one static Go binary (`~15–18 MB VmRSS`) without USB drives or extra proxy cores.
- **Full-Speed Direct WAN** — Non-VPN traffic stays untouched on MediaTek PPE/HWNAT hardware offload while matched domains, CIDRs, or MAC devices route through AmneziaWG 3.1+.
- **Native Keenetic Integration** — One coherent lifecycle over Keenetic HTTP RCI (`127.0.0.1:79`): DoH/IPv6 hardening, Split Wi-Fi (`br2`), hotspot discovery, and clean snapshot rollback.
- **Zero-Overhead Optional UI** — Fast CLI, `--json` automation, and logfmt logs by default (`0` open UI ports), with an embedded LAN-only WebUI ready on demand (`amnis webui enable`).

### Design Trade-offs & Non-Goals

- **KeeneticOS + Entware Only** — Tightly integrated with Keenetic HTTP RCI and NDM netfilter hooks; OpenWrt and generic Linux distros are outside scope.
- **Strict AmneziaWG 3.1+ Mode A Transport** — Legacy WireGuard, AWG `< 3.1`, Xray/VLESS, and Shadowsocks are intentionally excluded.
- **MIPSle CPU Crypto Ceiling** — On MT7621 (`KN-1011`), ChaCha20-Poly1305 throughput is CPU-bound (~30–50 Mbps tunneled); Direct WAN remains at full line rate.
- **Zero Telemetry** — Amnis never phones home or sends analytics.

---

## CLI Reference

| Command | Purpose |
| :--- | :--- |
| `amnis setup [--cli\|--webui\|--preset file]` | Dual Setup Wizard (`CLI` or `Web-UI` + QR) or headless JSON preset. |
| `amnis status [-w\|--watch] [--json]` | Live health report (`nwg0`/`awg0`, multi-profile PBR, DNS, IPSet, `VmRSS`, RX/TX). |
| `amnis doctor [--json]` | Streaming 5-stage live end-to-end self-diagnostics with remediation hints. |
| `amnis probe [--trace <domain>] [--json]` | Router hardware inventory or live DNS → IPSet → PBR trace. |
| `amnis devices [list\|set\|reset] [--json]` | Discover LAN clients and set per-device MAC policies (`split`/`full`/`direct`). |
| `amnis webui [status\|enable\|disable\|passwd]` | Manage optional LAN WebUI (`br0:9780`), QR link, and hidden-echo password reset. |
| `amnis vpn [list\|inspect\|add\|set\|apply\|del\|relay]` | Manage AmneziaWG 3.1+ profiles (`inspect`, `--backend`, `--json`) and Cascade Relay. |
| `amnis ulm [catalog\|list\|add-list\|add-domain\|sync\|update]` | Manage 13 curated lists, custom/external lists (`--bypass`, GitHub URL), domains/CIDRs, and SHA-256 OTA feed. |
| `amnis dns [list\|add\|del\|doh\|quic] [--json]` | Manage trusted DoH upstreams, toggle `ForceDoH`, or hot-apply VPN `BlockQUIC` (`UDP/443`). |
| `amnis start \| stop \| restart \| pause \| resume` | Manage foreground daemon or background Entware service (`S96amnis`). |
| `amnis logs [-q\|--queries] [-r\|--resources] [--level]` | Tail operational logfmt logs (filterable by level), DNS query stream, or resource heartbeats. |
| `amnis update [--check] [--version vX.Y.Z] [--force]` | Fail-closed SHA-256 OTA upgrade with smoke-check and `.bak` rollback. |
| `amnis collect [-o <file.tar.gz>]` | Generate a sanitized diagnostic archive (`[REDACTED]`). |
| `amnis uninstall [--full] [--yes]` | Safe confirmed cleanup and (`--full`) pre-install router DNS/IPv6 snapshot restore. |

---

## Documentation, Development & License

- **Documentation Site**: [amnisproject.github.io/amnis](https://amnisproject.github.io/amnis) · **Diátaxis Hub**: [`docs/index.md`](docs/index.md)
- **Key Specs**: [Architecture](docs/explanation/amnis-architecture.md) · [Installation](docs/how-to/installation-and-setup.md) · [CLI & Config](docs/reference/cli-and-config-spec.md) · [Hardware Profiles](docs/research/hardware-profiles.md) · [TSPU & AWG 3.1+](docs/research/tspu-and-awg31-analysis.md)
- **Community & Governance**: [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md) · [Security Policy](SECURITY.md) · [Code of Conduct](CODE_OF_CONDUCT.md) · [Roadmap](docs/roadmap.md)

```bash
task lint            # golangci-lint v2
task test            # go test -race ./... (including AST DIP, MIPS alignment & logging guards)
task web:build       # svelte-check + Vite 6 embedded SPA build
task lists:lint      # Validate lists/catalog.yaml, CIDR validity & IPSet budgets
task docs:build      # VitePress static documentation build
task secrets:verify  # SOPS AES256_GCM headers + Gitleaks scan
```

Released under the [MIT License](LICENSE).
