---
description: "Complete step-by-step installation, configuration, fw4/nftables coexistence, OTA upgrade, and troubleshooting guide for Amnis on OpenWrt 23.05, 24.10, and 25.12+."
---

# OpenWrt Installation & Setup (`fw4` / `nftables`)

This guide covers deploying **Amnis (`cmd/amnis-wrt`)** on **OpenWrt `23.05`**, **`24.10`**, and **`25.12+`** routers with `fw4` (`nftables`) and `procd`. Looking for **Keenetic (Entware)** instead? See [Keenetic Installation & Setup](installation-and-setup.md).

---

## 1. Prerequisites & Supported Hardware

| Requirement | Supported Specification |
| :--- | :--- |
| **OpenWrt Release** | **`23.05`**, **`24.10`**, **`25.12+`** with **`fw4` (`nftables`)** and `procd` (legacy `fw3`/`iptables` OpenWrt ≤ `21.02` is not supported) |
| **RAM** | **≥ 128 MB** (measured runtime `VmRSS`: `~12–16 MB` across `23.05`–`25.12`) |
| **Free Flash / Overlay** | **≥ 25–32 MB** (for `/usr/sbin/amnis` + bundled `/usr/bin/amneziawg-go` + ULM cache) |
| **Kernel Packages** | `kmod-tun`, `ca-bundle`, `curl` (plus `nftables-json` on `opkg` targets; auto-installed by installer) |
| **VPN Protocol** | **AmneziaWG 3.1+ Mode A** (`HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`, `I1`–`I5`) — legacy WireGuard and AWG `< 3.1` are strictly rejected |

### Architecture Matrix (`v1.2.0+` Official Release Assets)

Check your router's architecture via `uname -m`:

| `uname -m` | OpenWrt Arch | `.tar.gz` Archive | OpenWrt `.ipk` (`opkg`) |
| :--- | :--- | :--- | :--- |
| `x86_64` | `x86_64` | `amnis-wrt_<ver>_linux_amd64.tar.gz` | `amnis_<ver>_x86_64.ipk` |
| `aarch64` | `aarch64_generic` | `amnis-wrt_<ver>_linux_arm64.tar.gz` | `amnis_<ver>_aarch64_generic.ipk` |
| `armv7l` | `arm_cortex-a7_neon-vfpv4` | `amnis-wrt_<ver>_linux_armv7.tar.gz` | `amnis_<ver>_arm_cortex-a7_neon-vfpv4.ipk` |
| `mipsel` | `mipsel_24kc` | `amnis-wrt_<ver>_linux_mipsle_softfloat.tar.gz` | `amnis_<ver>_mipsel_24kc.ipk` |

> [!TIP]
> **OpenWrt `23.05` (EOL) package feed note:** Official `downloads.openwrt.org` mirrors may return HTTP `503` for EOL `23.05` feeds. Before installing `kmod-tun` / `curl`, point `/etc/opkg/distfeeds.conf` to `https://archive.openwrt.org/releases/23.05.5/...` and run `opkg update`.

---

## 2. Installation

Connect to your OpenWrt router over SSH (`ssh root@192.168.1.1`) and pick one of the three verified paths below.

### Method A: Automated Fail-Closed Installer (Recommended — `opkg` & `apk`)

Works identically on **OpenWrt `23.05`/`24.10` (`opkg`)** and **`25.12+` (`apk`)**. It installs runtime prerequisites (`kmod-tun`, `ca-bundle`, `curl`), fetches the latest official `.tar.gz` + `checksums-openwrt.txt`, verifies **SHA-256** (fail-closed), runs a smoke-check, and installs `/usr/sbin/amnis` + `/usr/bin/amneziawg-go`:

```sh
wget -qO- https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
```

Or with `curl` (you can also pin a release with `AMNIS_VERSION=v1.2.0`):

```sh
curl -fsSL https://raw.githubusercontent.com/AmnisProject/amnis/main/scripts/install-openwrt.sh | sh
```

### Method B: Official `.ipk` Package (`opkg` on OpenWrt `23.05` / `24.10`)

Download the `.ipk` matching your architecture and `checksums-openwrt.txt` from [GitHub Releases](https://github.com/AmnisProject/amnis/releases/latest), verify SHA-256, and install:

```sh
opkg update
opkg install kmod-tun ca-bundle curl nftables-json
sha256sum -c checksums-openwrt.txt --ignore-missing
opkg install ./amnis_<ver>_<arch>.ipk
```

### Method C: Manual `.tar.gz` Deployment (Air-Gapped / Minimal `apk` Images)

```sh
sha256sum -c checksums-openwrt.txt --ignore-missing
tar -xzf amnis-wrt_<ver>_linux_<arch>.tar.gz -C /tmp/amnis-pkg
install -m 0755 /tmp/amnis-pkg/amnis /usr/sbin/amnis
ln -sf /usr/sbin/amnis /usr/bin/amnis
install -m 0755 /tmp/amnis-pkg/amneziawg-go /usr/bin/amneziawg-go
```

---

## 3. Initial Provisioning (`amnis setup`)

### Interactive Setup Wizard (CLI or One-Time LAN WebUI + QR)

```sh
amnis setup
```

Choose **`[1] Native ANSI CLI`** or **`[2] One-Time LAN Web-UI + QR`** (`http://<br-lan-ip>:9780`). You will:
1. Confirm the LAN bridge (**`br-lan`** by default).
2. Import your **AmneziaWG 3.1+ Mode A** `.conf` file (paste text, upload file, or path under `/etc/amnis/vpn/`).
3. Select initial ULM 2.0 domain/CIDR lists (e.g. `amnis-ai-dev`, `amnis-youtube`, `amnis-telegram`, `amnis-ru-bypass`, `custom-local`).
4. Confirm DNS/IPv6 hardening (`force_doh: true` enables Amnis's **Built-in RFC 8484 Go DoH** resolver automatically; `disable_ipv6: true` suppresses `AAAA` leaks).

### Headless Provisioning (`--preset`)

Ideal for automated deployments, CI labs, or router re-flashes:

```sh
mkdir -p /etc/amnis/vpn
cat <<'EOF' > /etc/amnis/preset.json
{
  "bridge": "br-lan",
  "vpn_profile": "/etc/amnis/vpn/awg31.conf",
  "ulm_providers": ["amnis-ai-dev", "amnis-youtube", "amnis-telegram", "amnis-ru-bypass", "custom-local"],
  "disable_ipv6": true,
  "force_doh": true,
  "local_dns_upstream": "127.0.0.1:53"
}
EOF
amnis setup --preset /etc/amnis/preset.json
```

`amnis setup` automatically registers and enables the native **`procd`** service (`/etc/init.d/amnis`), installs the `fw4` forward include (`/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft`), starts the daemon, and verifies DNS + VPN readiness.

---

## 4. How Amnis Integrates with OpenWrt (`fw4`, `procd`, DNS)

- **Isolated `table inet amnis`:** Amnis never mutates `table inet fw4` rules. Every `nft` mutation is applied atomically via `nft -f -`, and `fw4 reload` never clobbers Amnis sets or policies.
- **8-Bit Conntrack Mark Mask (`& 0xff`):** Amnis uses only the lower 8 bits (`0x64..0x73/0xff`) of `ct mark`/`meta mark`, preserving the upper 24 bits for **`mwan3`** and **`SQM` (`cake`/`fq_codel`)**.
- **`fw4` Flow Offloading Coexistence (`flow_offloading=1`):** The forward hook `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` accepts marked VPN traffic (`meta mark & 0xff != 0`) before `fw4`'s `flow offload @ft` statement. Direct WAN stays hardware/software-offloaded while VPN flows are never bypassed.
- **Anti-Blackhole DNS Interception:** Amnis sets `net.ipv4.conf.<bridge>.route_localnet=1` and redirects LAN UDP/TCP `:53` to `127.0.0.1:9753` inside `table inet amnis`. On `amnis stop`, `nft delete table inet amnis` removes the redirect in `<10 ms`, instantly restoring stock `dnsmasq` with zero DNS blackhole.
- **Built-in RFC 8484 Go DoH + Local Zones:** External queries resolve over encrypted HTTPS (Cloudflare / Quad9 / Google DoH) directly inside Amnis without needing `https-dns-proxy`, while `.lan` and corporate split-DNS zones (`amnis dns zone add`) forward to `127.0.0.1:53` or Site-to-Site DNS peers.
- **Native MAC Policies & Host Discovery:** Per-device `split` / `full` / `direct` rules use native `nftables` `ether saddr` sets (no `xt_mac` kmod required). LAN hostnames are discovered via `ubus call luci-rpc getHostHints` with automatic fallback to `/tmp/dhcp.leases` + `/proc/net/arp` (works on headless images without LuCI).

---

## 5. Verification, Daily Operations & WebUI

```sh
amnis doctor                     # 5-stage live self-test (Daemon, AWG, nftables/PBR, DNS, Egress)
amnis status                     # Compact live dashboard (VmRSS, awg0, routes, IPSet/nft sets)
amnis probe --trace chatgpt.com  # Live ULM -> DNS -> nft set -> PBR trace
nft list table inet amnis        # Inspect atomic nftables rules & intervals
amnis devices list               # Show LAN devices discovered via ubus / DHCP / ARP
```

### Opt-In Embedded WebUI (`77.5 KB` gzip · Installable PWA · Disabled by Default) & Native LuCI Launcher

```sh
amnis webui enable               # Enables LAN-only WebUI on http://<br-lan-ip>:9780 (prints QR)
amnis webui passwd               # Change WebUI password (bcrypt, hidden echo)
amnis webui disable              # Stop listener immediately (0 open ports, 0 extra RAM)
```

- **Native LuCI Launcher (`Services → Amnis`):** On OpenWrt routers with LuCI installed, Amnis automatically registers a lightweight declarative JS menu entry (`~4 KB`, zero Lua, safe no-op on headless images) under **Services → Amnis**. It displays live `procd` status/PID, Start/Restart/Stop buttons, and an **Open Amnis WebUI** button that opens `:9780` in a new tab (`noopener,noreferrer`, preserving `X-Frame-Options: DENY` and avoiding HTTPS/HTTP mixed content). Its `rpcd` ACL is strictly Zero-Trust (`service.list`, `rc.list`, `rc.init`, and read-only access solely to `/var/run/amnis-webui.port` — never `/etc/amnis/amnis.json`).
- **Installable PWA:** The embedded WebUI ships with a Web App Manifest, custom app icons, and a Zero-Trust App Shell Service Worker (`/api/*` stays strictly `NetworkOnly`), so you can pin it to your phone or desktop home screen.

> [!NOTE]
> OpenWrt uses the exact same embedded Svelte 5 WebUI as Keenetic, automatically adapting platform capabilities (hiding Keenetic-only Split Wi-Fi `br2`, defaulting bridge hints to `br-lan`, and displaying `nftables` set telemetry).

---

## 6. OTA Updates & Clean Uninstall

### Fail-Closed SHA-256 OTA Upgrade

```sh
amnis update --check             # Check latest GitHub Release without installing
amnis update                     # Download amnis-wrt_<ver>_<arch>.tar.gz, verify checksums-openwrt.txt, restart procd
amnis update --version v1.2.0    # Pin a specific tag
```

### Clean Zero-Drift Uninstall

```sh
amnis uninstall --full           # Stops procd, deletes table inet amnis, removes fw4 include, LuCI launcher, /etc/init.d/amnis, binaries & config
```

---

## 7. Troubleshooting & Field Notes

| Symptom | Root Cause | Resolution |
| :--- | :--- | :--- |
| **`uclient-fetch` hangs or fails on GitHub Releases download** | Stock OpenWrt `uclient-fetch` can stall on GitHub `objects.githubusercontent.com` 302 redirects. | Install `curl` + `ca-bundle` (`opkg install curl ca-bundle` or `apk add curl ca-bundle`) and re-run `install-openwrt.sh`. |
| **`opkg update` returns HTTP `503` on OpenWrt `23.05`** | OpenWrt `23.05` feeds moved to archive mirrors after EOL. | Replace `downloads.openwrt.org` with `archive.openwrt.org` in `/etc/opkg/distfeeds.conf`. |
| **`amnis doctor [2/5]` fails with `tun` device error** | `kmod-tun` kernel module is missing. | Run `opkg install kmod-tun` (or `apk add kmod-tun`) and `amnis restart`. |
| **LAN DNS queries fail while daemon is running** | `route_localnet=1` was reset by a custom script or `sysctl.d`. | Run `amnis restart` or `sysctl -w net.ipv4.conf.br-lan.route_localnet=1`. Verify `nft list chain inet amnis dns_dstnat`. |
| **VPN traffic bypasses `awg0` when `flow_offloading=1` is enabled** | `fw4` was upgraded or include file removed manually. | Confirm `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` exists, then run `fw4 reload && amnis restart`. |
| **Need deeper E2E testing before production rollout** | — | See [OpenWrt Multi-Version PVE Validation Lab](openwrt-pve-validation-lab.md) for the reproducible `128 MB RAM` testbench (`23.05` / `24.10` / `25.12`). |
