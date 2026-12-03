# Keenetic Installation & Setup Guide (Entware)

This guide covers installing, configuring, upgrading, and cleanly removing **Amnis (`cmd/amnis`)** on a **Keenetic** router with Entware (`/opt`). Looking for **OpenWrt (`23.05` / `24.10` / `25.12+` · `fw4`/`nftables`)** instead? See the dedicated [OpenWrt Installation & Setup Guide](openwrt-setup.md).

---

## 1. Prerequisites

- **Router**: Keenetic router with Entware installed on `/opt` (MIPSle `MT7621` or ARM64 `MT7622`/`MT7981`/`MT7986`). Need Entware first? Follow our [Entware Setup Guide (USB & Internal Flash, ARM64 / MIPSle)](entware-setup.md).
- **Firmware**:
  - **KeeneticOS 5.2+**: Uses native kernel RCI AmneziaWG 3.1+ Mode A (`nwgX`).
  - **KeeneticOS 4.x – 5.1**: Uses bundled userspace `amneziawg-go` v3.1+ Mode A (`awg0` via `/dev/net/tun`).
- **VPN Profile**: A valid **AmneziaWG 3.1+ Mode A** `.conf` file or `vpn://` URI (legacy WireGuard and AWG `< 3.1` are strictly rejected).
- **SSH Access**: Entware SSH enabled (typically port `222`).

---

## 2. Installation

### Option A: One-Line Fail-Closed Installer (Recommended)

Connect to your router over Entware SSH (port `222`) and run:

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install.sh | sh
```

What `install.sh` performs:
1. Detects architecture (`linux_mipsle_softfloat`, `linux_arm64`, or `linux_amd64`).
2. Detects conflicting **KVAS** installations (offers interactive removal; in non-interactive pipelines, removal is skipped unless `--purge-kvas` is passed).
3. Installs required Entware packages (`iptables`, `ipset`, `libipset`, `ca-bundle`, `curl`) and loads `tun.ko` if `/dev/net/tun` is absent.
4. Downloads the release tarball and `checksums-<arch>.txt` into a private `mktemp -d` directory and enforces **fail-closed SHA-256 verification**.
5. Atomically installs `/opt/sbin/amnis` (symlinked to `/opt/bin/amnis`) and verified `amneziawg-go` v3.1+ (`/opt/bin/amneziawg-go`).
6. Launches the interactive `amnis setup` Dual Wizard.

### Option B: Native Entware `.ipk` Package

Download the matching `.ipk` asset (`mipsel-3.4` or `aarch64-3.10`) from Releases, verify against `checksums-<arch>.txt`, and install via `opkg`:

```sh
opkg install amnis_<version>_aarch64-3.10.ipk
amnis setup
```

---

## 3. Dual Setup Wizard (`amnis setup`)

`amnis setup` starts with a **Dual Wizard** choice:
- **`[1]` Native ANSI CLI** — Zero-dependency 4-step terminal wizard (keeps WebUI disabled: `0` open ports, `0` extra RAM).
- **`[2]` LAN WebUI (`br0:9780`)** — Starts the embedded Svelte 5 SPA (`75.8 KB` gzip, EN + RU, Dark/Light/Auto, mobile-first) with a one-time setup token (with automatic port fallback if `:9780` is busy) and renders a **compact ANSI QR code** in the terminal so you can finish onboarding from your phone.

Both paths execute the same unified setup engine (`internal/core/setup/`):

1. **System Audit & Network Segment**:
   - Inspects KeeneticOS version, DoH/DoT components, AWG 3.1 readiness, and KVAS conflicts.
   - Choose **`[1]` Main Home LAN (`br0`)** or **`[2]` Dedicated Split Wi-Fi** (auto-allocates a free Keenetic Bridge segment with custom SSID, WPA2 password, and gateway CIDR, while keeping main LAN devices reachable via RFC1918 bypass).
2. **AmneziaWG 3.1+ Mode A Profile & Optional Cascade Relay**:
   - Pick an existing profile from `/opt/etc/amnis/vpn/`, bind a router-owned KeeneticOS 5.2+ tunnel (`SystemProvisioner`), or paste a `vpn://` URI / `[Interface]` block directly (AmneziaVPN 5.1.1.10+ cascade fields auto-populate Relay settings).
3. **ULM 2.0 Unlock & Bypass Lists**:
   - Choose from **13 curated built-in lists** (`amnis-ai-dev`, `amnis-dev-tools`, `amnis-youtube`, `amnis-music`, `amnis-telegram` L7+L3, `amnis-discord`, `amnis-meta`, `amnis-x`, `amnis-ru-bypass` at `route_id=0`, plus optional streaming/calls/social/gaming and community lists).
4. **Router Hardening & Activation**:
   - Toggle IPv6 stack lockdown + `AAAA` stripping (recommended: `Y`).
   - Toggle Trusted DoH enforcement + ISP DNS muting (recommended: `Y`).
   - Optionally enter a local DNS upstream (e.g. AdGuard Home `192.168.1.2:5353`).
   - Persists `/opt/etc/amnis/amnis.json`, installs `/opt/etc/ndm/netfilter.d/100-amnis-dns` and `/opt/etc/init.d/S96amnis`, and starts the daemon.

---

## 4. Non-Interactive Preset Setup

For automated deployments or testbench runs:

```sh
amnis setup --preset /opt/etc/amnis/preset.json
# or via stdin:
cat preset.json | amnis setup --stdin-json
```

Example `preset.json`:

```json
{
  "bridge": "br0",
  "vpn_profile": "my-awg31.conf",
  "ulm_providers": ["itdog-inside", "itdog-youtube", "itdog-discord", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": ""
}
```

For Split Wi-Fi provisioning via preset, add `split_wifi_ssid`, `split_wifi_password`, and `split_wifi_subnet` (leaving `"bridge": ""` or specifying a target bridge).

---

## 5. Verification, Upgrades & Removal

### Verify Live Health & Manage Devices / WebUI
```sh
amnis status                   # Instant ANSI summary (use -w for live 2s refresh)
amnis doctor                   # 5-stage E2E check: PID, AWG link, PBR, DNS :9753, egress
amnis probe --trace chatgpt.com # Trace ULM match (Matched List) -> DNS -> IPSet -> egress route
amnis devices list             # List LAN clients, MAC policies (split/full/direct) & VPN traffic
amnis dns quic on              # Optional: block UDP/443 QUIC on VPN (SmartTube / AndroidTV fix)
amnis webui enable             # Optional: start LAN-only Svelte 5 WebUI (br0:9780) + QR
```

### In-Place OTA Upgrade
```sh
amnis update                  # Fetches latest release, verifies SHA-256, swaps atomically, restarts
amnis update --version v1.2.0
```

### Clean Uninstall
```sh
amnis uninstall         # Stops daemon, flushes kernel/PBR/NDM rules, removes binaries & hooks, keeps config
amnis uninstall --full  # Same + removes /opt/etc/amnis, /opt/var/amnis, and all rotating logs
```

## See Also
- [OpenWrt Installation & Setup Guide (`fw4` / `nftables`)](openwrt-setup.md)
- [CLI & Configuration Reference](../reference/cli-and-config-spec.md)
- [Hardware Validation Pipeline](hardware-validation-pipeline.md)
