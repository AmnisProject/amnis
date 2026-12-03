---
layout: home

hero:
  name: AMNIS
  text: Policy-Based AmneziaWG 3.1+ Engine for Keenetic
  tagline: Single-binary Go orchestrator (~18 MB RAM) with DNS micro-proxy, Netlink IPSets, per-device MAC policies, and an opt-in 72 KB Svelte 5 WebUI.
  image:
    light: /logo-mark-light.svg
    dark: /logo-mark.svg
    alt: Amnis
  actions:
    - theme: brand
      text: Quick Start
      link: /how-to/installation-and-setup
    - theme: alt
      text: Architecture
      link: /explanation/amnis-architecture
    - theme: alt
      text: CLI Reference
      link: /reference/cli-and-config-spec

features:
  - icon: 🛡️
    title: AmneziaWG 3.1+ Mode A & Relay
    details: Native KeeneticOS 5.2+ kernel tunnels (nwg0), router-owned SystemProvisioner, or supervised amneziawg-go (awg0 + handshake watchdog) with optional Cascade Relay.
  - icon: ⚡
    title: Embedded Footprint (No USB)
    details: Compiled with Go 1.27.4 & Tailscale Go 1.27.4 for MIPSle softfloat and ARM64 Kernel 4.9. Fits in internal flash and preserves MediaTek PPE/HWNAT offload for Direct WAN.
  - icon: 🧭
    title: ULM 2.0 & Synchronous DNS
    details: UDP+TCP DNS micro-proxy (:9753) with lazy Radix Tree, 13 curated built-in lists (including amnis-ru-bypass), custom/external lists (v2fly/dnsmasq/Clash/GitHub), L3 CIDR Netlink injection, and SHA-256 OTA feed.
  - icon: 🧩
    title: Per-Device Policies & FastNAT-Safe Accounting
    details: Up to 16 routing tables (0x64..0x73/0xff), RCI hotspot discovery, per-MAC Split/Full/Direct policies (xt_mac + IPSet fallback), FastNAT-safe nf_conntrack VPN RX/TX accounting, and VPN-scoped QUIC blocking (AMNIS_QUIC).
  - icon: 🖥️
    title: Opt-In 72 KB Embedded WebUI
    details: Svelte 5 SPA (EN + RU, Dark/Light/Auto, br0:9780, bcrypt + CSRF, live SSE DNS Inspector with root-domain 1-click fix, 1-click OTA updates, auto-save lists & Dual Wizard QR). Disabled by default — 0 ports, 0 extra RAM.
  - icon: 🔒
    title: Zero-Leak & Zero-Drift Rollback
    details: Automated ISP DNS stripping, DoH enforcement, AAAA/IPv6 lockdown, fail-closed SHA-256 OTA with .bak rollback, and full snapshot restoration on uninstall.
---

## Quick Start

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
amnis setup
```

<div style="display: grid; gap: 16px; margin: 20px 0;">
  <img src="/cli-preview.svg" alt="Amnis CLI Preview" style="width: 100%; border-radius: 12px;" />
  <img src="/webui-preview.svg" alt="Amnis Embedded WebUI Preview" style="width: 100%; border-radius: 12px;" />
</div>

## Documentation Map (Diátaxis)

| Section | Start Here |
| :--- | :--- |
| **How-To Guides** | [Entware Setup (USB & Flash)](how-to/entware-setup.md) · [Installation & Setup](how-to/installation-and-setup.md) · [Development & CI/CD](how-to/amnis-development-pipeline.md) · [Hardware Validation (Keenetic)](how-to/hardware-validation-pipeline.md) · [OpenWrt PVE Validation Lab](how-to/openwrt-pve-validation-lab.md) |
| **Explanation** | [Amnis Architecture](explanation/amnis-architecture.md) · [Ironclad PBR Orchestration](explanation/ironclad-pbr-orchestration.md) · [ULM Manifesto](explanation/ulm-manifesto.md) |
| **Reference** | [CLI & Configuration](reference/cli-and-config-spec.md) · [Ironclad DNS Core](reference/ironclad-dns-core-spec.md) · [Keenetic RCI Spec](reference/keenetic-rci-ultimate-spec.md) · [MIPS Standard](reference/mips-compatibility-standard.md) · [Engineering Standards](reference/engineering-standards.md) · [Logging Standard](reference/logging-standard.md) |
| **Platform Research** | [Hardware Profiles](research/hardware-profiles.md) · [TSPU & AWG 3.1+ Analysis](research/tspu-and-awg31-analysis.md) · [MIPS Chronicle](research/mips-stabilization-chronicle.md) · [PPE / HWNAT / WED](research/hardware-acceleration-ppe-wed.md) · [IPSet Netlink](research/ipset-netlink-realization.md) |
| **Project** | [Roadmap](roadmap.md) · [AGENTS.md](https://github.com/AmnisProject/amnis/blob/main/AGENTS.md) · [Security Policy](https://github.com/AmnisProject/amnis/blob/main/SECURITY.md) |
