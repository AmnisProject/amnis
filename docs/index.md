---
layout: home

hero:
  name: AMNIS
  text: Policy-Based AmneziaWG 3.1+ Engine for Keenetic & OpenWrt
  tagline: Single-binary Go orchestrator (~15–19 MB RAM) with DNS micro-proxy, IPSet / fw4 nftables PBR, per-device MAC policies, and a unified opt-in 75.8 KB Svelte 5 WebUI.
  image:
    light: /logo-mark-light.svg
    dark: /logo-mark.svg
    alt: Amnis
  actions:
    - theme: brand
      text: Keenetic Quick Start
      link: /how-to/installation-and-setup
    - theme: brand
      text: OpenWrt Quick Start
      link: /how-to/openwrt-setup
    - theme: alt
      text: Architecture
      link: /explanation/amnis-architecture
    - theme: alt
      text: CLI Reference
      link: /reference/cli-and-config-spec

features:
  - icon: 🛡️
    title: AmneziaWG 3.1+ Mode A & Cascade Relay
    details: Native KeeneticOS 5.2+ kernel tunnels (nwg0), router-owned SystemProvisioner, or bundled userspace amneziawg-go (awg0 + handshake watchdog) on Keenetic 4.x–5.1 and OpenWrt 23.05–25.12+, with optional Cascade Relay & HA Failover.
  - icon: ⚡
    title: Embedded Multi-Platform Footprint
    details: Static Go 1.27.5 & Tailscale Go 1.27.5 binaries for MIPSle softfloat, ARMv7, ARM64, and AMD64 (~12–19 MB VmRSS). Preserves MediaTek PPE/HWNAT offload on Keenetic and fw4 flow_offloading=1 on OpenWrt.
  - icon: 🧭
    title: ULM 2.0, Built-in DoH & Synchronous DNS
    details: UDP+TCP DNS micro-proxy (:9753) with lazy Radix Tree, Built-in RFC 8484 Go DoH, Split-DNS zones, 13 curated built-in lists (including amnis-ru-bypass), external lists (v2fly/dnsmasq/Clash/GitHub), and L3 CIDR injection.
  - icon: 🧩
    title: Dual Data Plane (IPSet & fw4 nftables)
    details: Up to 16 routing tables (0x64..0x73/0xff, mwan3/SQM-safe), Netlink hash:net IPSets + iptables on Keenetic or isolated atomic table inet amnis on OpenWrt, per-MAC Split/Full/Direct policies, FastNAT-safe conntrack accounting, and VPN-scoped BlockQUIC.
  - icon: 🖥️
    title: Unified Opt-In 75.8 KB Embedded WebUI
    details: Platform-aware Svelte 5 SPA (EN + RU, Dark/Light/Auto, LAN-only :9780, bcrypt + CSRF, live SSE DNS Inspector with root-domain 1-click fix, 1-click OTA updates, auto-save lists & Dual Wizard QR). Disabled by default — 0 ports, 0 extra RAM.
  - icon: 🔒
    title: Zero-Leak & Zero-Drift Rollback
    details: Anti-blackhole DNS interception, ISP DNS stripping, DoH enforcement, AAAA/IPv6 suppression, fail-closed SHA-256 OTA with .bak rollback, and clean zero-drift uninstall on both platforms.
---

## Quick Start

### Keenetic (Entware · MIPSle & ARM64)

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
amnis setup
```

### OpenWrt (`23.05` / `24.10` / `25.12+` · `fw4` / `nftables` · `x86_64` / `arm64` / `armv7` / `mipsel`)

```sh
wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
amnis setup
```

<div style="display: grid; gap: 16px; margin: 20px 0;">
  <img src="/cli-preview.svg" alt="Amnis CLI Preview" style="width: 100%; border-radius: 12px;" />
  <img src="/webui-desktop.png" alt="Amnis Embedded WebUI Desktop Dashboard" style="width: 100%; border-radius: 12px;" />
  <div style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; max-width: 720px; margin: 0 auto;">
    <img src="/webui-mobile-dashboard.png" alt="Amnis Mobile PWA Dashboard" style="width: 100%; border-radius: 16px;" />
    <img src="/webui-mobile-dns.png" alt="Amnis Mobile PWA Live DNS Inspector" style="width: 100%; border-radius: 16px;" />
  </div>
</div>

## Documentation Map (Diátaxis)

| Section | Start Here |
| :--- | :--- |
| **How-To Guides** | [Keenetic: Entware Setup](how-to/entware-setup.md) · [Keenetic: Installation & Setup](how-to/installation-and-setup.md) · [OpenWrt: Installation & Setup (fw4)](how-to/openwrt-setup.md) · [Development & CI/CD](how-to/amnis-development-pipeline.md) · [Hardware Validation (Keenetic)](how-to/hardware-validation-pipeline.md) · [OpenWrt PVE Validation Lab](how-to/openwrt-pve-validation-lab.md) |
| **Explanation** | [Amnis Architecture](explanation/amnis-architecture.md) · [Ironclad PBR Orchestration](explanation/ironclad-pbr-orchestration.md) · [ULM Manifesto](explanation/ulm-manifesto.md) · [ADR-0001: OpenWrt Monorepo Target](adr/0001-openwrt-monorepo-target.md) |
| **Reference** | [CLI & Configuration](reference/cli-and-config-spec.md) · [Ironclad DNS Core](reference/ironclad-dns-core-spec.md) · [Keenetic RCI Spec](reference/keenetic-rci-ultimate-spec.md) · [MIPS Standard](reference/mips-compatibility-standard.md) · [Engineering Standards](reference/engineering-standards.md) · [Logging Standard](reference/logging-standard.md) |
| **Platform Research** | [Hardware Profiles](research/hardware-profiles.md) · [TSPU & AWG 3.1+ Analysis](research/tspu-and-awg31-analysis.md) · [MIPS Chronicle](research/mips-stabilization-chronicle.md) · [PPE / HWNAT / WED](research/hardware-acceleration-ppe-wed.md) · [IPSet Netlink](research/ipset-netlink-realization.md) |
| **Project** | [Roadmap](roadmap.md) · [AGENTS.md](https://github.com/AmnisProject/amnis/blob/main/AGENTS.md) · [Security Policy](https://github.com/AmnisProject/amnis/blob/main/SECURITY.md) |
