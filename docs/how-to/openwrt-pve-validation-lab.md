---
description: "Reproducible Proxmox VE (PVE) multi-version OpenWrt (23.05 / 24.10 / 25.12) end-to-end validation lab for cmd/amnis-wrt."
---

# OpenWrt Multi-Version PVE Validation Lab (`cmd/amnis-wrt`)

This guide reproduces the isolated **Proxmox VE (PVE)** testbench used to validate `cmd/amnis-wrt` across three major OpenWrt release series (**23.05**, **24.10**, and **25.12**) under embedded memory constraints (**128 MB RAM** per router VM) with a live **AmneziaWG 3.1+ Mode A** tunnel, a real LAN client behind `br-lan`, Site-to-Site RFC1918 + Split-DNS, Per-Device MAC policies, `fw4` software flow offloading, cold `procd` reboots, and zero-drift uninstall.

## Validation Matrix (Verified 2026-12-03)

| OpenWrt Release | Kernel | `nftables` | Package Manager | RAM Budget | Measured `VmRSS` | `amnis doctor` (Cold & Post-Reboot) | E2E Stages (`10/10`) |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **OpenWrt `23.05.5`** | `5.15.167` | `v1.0.8` | `opkg` (`.ipk`) | `128 MB` | `14.6–14.7 MB` | `5/5 PASS` | **10/10 PASS** |
| **OpenWrt `24.10.8`** | `6.6.144` | `v1.1.1` | `opkg` (`.ipk`) | `128 MB` | `15.4–15.9 MB` | `5/5 PASS` | **10/10 PASS** |
| **OpenWrt `25.12.6`** | `6.12.112` | `v1.1.6` | `apk` | `128 MB` | `15.4–15.9 MB` | `5/5 PASS` | **10/10 PASS** |

> [!NOTE]
> All three runs validated live UDP+TCP DNS DNAT (`route_localnet=1` + `dnat ip to 127.0.0.1:9753`), Built-in RFC 8484 Go DoH, `AAAA=0` suppression, `nft set inet amnis amnis_unlock` auto-injection, `~940 KB` HTTPS transfers over `awg0` (MTU 1340 + `TCPMSS`) vs `0 B` tunnel delta for Direct WAN domains, Site-to-Site RFC1918 (`10.77.0.0/24`) + Split-DNS (`*.corp.internal`), LAN anti-lockout, Per-Device `ether saddr` (`full_vpn` / `direct` / `split`) with zero WAN neighbor leaks, LAN-only WebUI (`br-lan:9780` HTTP 200, WAN blocked), `fw4 reload` + `flow_offloading=1` coexistence, anti-blackhole `amnis stop`, cold `procd` reboot, and zero-drift `amnis uninstall --full --yes`.

---

## Lab Topology

No changes to the PVE host `/etc/network/interfaces` are required when `vmbr0` has `bridge-vlan-aware yes`:

```text
  [WAN / Lab Management: vmbr0 untagged, e.g. 198.51.100.0/24]
     │
     ├── VM 918 (amnis-awg-peer, Debian, 512 MB RAM)
     │     • amneziawg-go 3.1+ Mode A server (awg0: 10.66.0.1/24, UDP :51820)
     │     • nftables NAT masquerade (10.66.0.0/24 -> WAN)
     │     • Site-to-Site HTTP (:8080) & Split-DNS (:53, *.corp.internal) on 10.77.0.1/24
     │
     └── VM 911 / 912 / 913 (OpenWrt 23.05.5 / 24.10.8 / 25.12.6 — 128 MB RAM, booted one at a time)
           • net1 (eth1): WAN on vmbr0 untagged
           • net0 (eth0 -> br-lan, 192.168.1.1/24): isolated VLAN tag 120 (vmbr0,tag=120)
                 │
                 └── VM 919 (amnis-wrt-client, Debian, 512 MB RAM)
                       • net0 (eth0): DHCP client on vmbr0,tag=120 (192.168.1.x, gw/DNS 192.168.1.1)
                       • Accessed via SSH ProxyCommand through the active OpenWrt VM
```

---

## Step 1 — Build Lab Artifacts (`amd64`)

```bash
export LAB="/tmp/amnis-openwrt-lab"
mkdir -p "$LAB"

# 1. Build cmd/amnis-wrt (static linux/amd64)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags="-s -w -X main.version=v1.2.0-beta.lab" \
  -o "$LAB/amnis-wrt" ./cmd/amnis-wrt

# 2. Build amneziawg-go 3.1+ Mode A (verify header_protection_key marker)
git clone --depth 1 --branch master https://github.com/amnezia-vpn/amneziawg-go.git "$LAB/awg-src"
(cd "$LAB/awg-src" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$LAB/amneziawg-go" .)
strings "$LAB/amneziawg-go" | grep -m1 "header_protection_key"

# 3. Package OpenWrt .ipk (for 23.05 / 24.10 opkg targets)
scripts/build-openwrt-ipk.sh \
  --version 1.2.0-beta --arch x86_64 \
  --bin "$LAB/amnis-wrt" --awg "$LAB/amneziawg-go" \
  --out "$LAB/amnis_1.2.0-beta_x86_64.ipk"
```

---

## Step 2 — Provision Ephemeral VMs on PVE

Adjust `WAN_SUBNET` / `WAN_GW` / `TPL_ID` (Debian cloud-init template) / `STORAGE` (`local-zfs`) to match your PVE host:

```bash
PUBKEY_B64="$(base64 -w0 ~/.ssh/id_ed25519.pub)"
ssh pve bash -s "$PUBKEY_B64" <<'REMOTE'
set -eu
LABDIR="/tmp/amnis-openwrt-lab"
mkdir -p "$LABDIR"
printf '%s' "$1" | base64 -d > "$LABDIR/id_ed25519.pub"
PUBKEY="$(cat "$LABDIR/id_ed25519.pub")"

# 1. Clone AWG 3.1+ peer (918) and isolated LAN client (919) from Debian cloud-init template 900
qm clone 900 918 --name amnis-awg-peer --full 0
qm set 918 --memory 512 --cores 1 --ciuser root --sshkeys "$LABDIR/id_ed25519.pub" \
  --net0 virtio,bridge=vmbr0 --ipconfig0 ip=198.51.100.218/24,gw=198.51.100.1 --nameserver 1.1.1.1
qm start 918

qm clone 900 919 --name amnis-wrt-client --full 0
qm set 919 --memory 512 --cores 1 --ciuser root --sshkeys "$LABDIR/id_ed25519.pub" \
  --net0 virtio,bridge=vmbr0,tag=120 --ipconfig0 ip=dhcp
qm start 919

# 2. Prepare OpenWrt x86/64 ext4-combined images with pre-seeded SSH key + WAN UCI defaults
create_openwrt_vm() {
  local vmid="$1" name="$2" ver="$3" url="$4" wan_ip="$5"
  local img="$LABDIR/openwrt-${ver}.img"
  curl -fsSL -o "${img}.gz" "$url"
  # OpenWrt appends firmware metadata after gzip stream; exit code 2 (trailing garbage) is expected.
  gunzip -f "${img}.gz" || [ "$?" -eq 2 ]
  truncate -s 256M "$img"
  echo ", +" | sfdisk -N 2 --no-reread "$img" >/dev/null 2>&1 || true

  local loopdev
  loopdev="$(losetup -fP --show "$img")"
  e2fsck -f -y "${loopdev}p2" >/dev/null 2>&1 || true
  resize2fs "${loopdev}p2" >/dev/null 2>&1 || true

  mkdir -p /mnt/amnis-owrt
  mount "${loopdev}p2" /mnt/amnis-owrt
  mkdir -p /mnt/amnis-owrt/etc/dropbear /mnt/amnis-owrt/etc/uci-defaults
  printf '%s\n' "$PUBKEY" > /mnt/amnis-owrt/etc/dropbear/authorized_keys
  chmod 0600 /mnt/amnis-owrt/etc/dropbear/authorized_keys

  cat > /mnt/amnis-owrt/etc/uci-defaults/99-amnis-lab <<UCI
#!/bin/sh
uci set system.@system[0].hostname='${name}'
uci set network.wan.proto='static'
uci set network.wan.ipaddr='${wan_ip}'
uci set network.wan.netmask='255.255.255.0'
uci set network.wan.gateway='198.51.100.1'
uci add_list network.wan.dns='1.1.1.1'
uci commit network
uci add firewall rule
uci set firewall.@rule[-1].name='Allow-Lab-SSH-WAN'
uci set firewall.@rule[-1].src='wan'
uci set firewall.@rule[-1].proto='tcp'
uci set firewall.@rule[-1].dest_port='22'
uci set firewall.@rule[-1].target='ACCEPT'
uci commit firewall
uci commit system
exit 0
UCI
  chmod 0755 /mnt/amnis-owrt/etc/uci-defaults/99-amnis-lab
  sync
  umount /mnt/amnis-owrt
  losetup -d "$loopdev"

  qm create "$vmid" --name "$name" --memory 128 --cores 1 --ostype l26 \
    --scsihw virtio-scsi-single --serial0 socket --vga serial0 \
    --net0 virtio,bridge=vmbr0,tag=120 \
    --net1 virtio,bridge=vmbr0
  qm importdisk "$vmid" "$img" local-zfs --format raw >/dev/null
  qm set "$vmid" --scsi0 "local-zfs:vm-${vmid}-disk-0" --boot order=scsi0
  rm -f "$img"
}

create_openwrt_vm 911 amnis-wrt-2305 23.05.5 "https://archive.openwrt.org/releases/23.05.5/targets/x86/64/openwrt-23.05.5-x86-64-generic-ext4-combined.img.gz" 198.51.100.211
create_openwrt_vm 912 amnis-wrt-2410 24.10.8 "https://downloads.openwrt.org/releases/24.10.8/targets/x86/64/openwrt-24.10.8-x86-64-generic-ext4-combined.img.gz" 198.51.100.212
create_openwrt_vm 913 amnis-wrt-2512 25.12.6 "https://downloads.openwrt.org/releases/25.12.6/targets/x86/64/openwrt-25.12.6-x86-64-generic-ext4-combined.img.gz" 198.51.100.213
REMOTE
```

---

## Step 3 — Configure the Ephemeral AWG 3.1+ Mode A Peer (`VM 918`)

Generate ephemeral X25519 keypairs + `HeaderProtectionKey` + `PresharedKey` (never reuse production keys). Note that AmneziaWG 3.1+ Mode A requires **`S4 >= 12`** when `HeaderProtectionKey` is enabled, and boolean values (`true`) for `RandomTrailers` and `DisableCookies`.

Configure `VM 918` with:
1. `amneziawg-go -f awg0` (`10.66.0.1/24`, MTU `1340`, UDP `51820`, `AllowedIPs = 10.66.0.2/32, 192.168.1.0/24`).
2. `net.ipv4.ip_forward=1` and `nftables` `ip saddr 10.66.0.0/24 oifname "eth0" masquerade`.
3. Loopback test subnet `ip addr replace 10.77.0.1/24 dev lo` with an HTTP marker server on `10.77.0.1:8080` (`AMNIS_S2S_OK`) and a UDP DNS responder on `10.77.0.1:53` returning `10.77.0.1` for `*.corp.internal`.

---

## Step 4 — Execute the 10-Stage Validation Matrix (Per OpenWrt Version)

Boot one OpenWrt VM at a time (`911`, then `912`, then `913`), reset `919` so it obtains a fresh DHCP lease on `br-lan`, and verify all 10 stages:

1. **Package Install**:
   - OpenWrt `23.05.5` (EOL): switch `/etc/opkg/distfeeds.conf` from `downloads.openwrt.org` to `archive.openwrt.org`, then `opkg update && opkg install /tmp/amnis_*.ipk` (auto-installs `kmod-tun`).
   - OpenWrt `24.10.8`: `opkg update && opkg install /tmp/amnis_*.ipk`.
   - OpenWrt `25.12.6` (`apk`): `apk update && apk add kmod-tun ca-bundle`, install `amnis-wrt` -> `/usr/sbin/amnis` (+ symlink `/usr/bin/amnis`), `amneziawg-go` -> `/usr/bin/amneziawg-go`, and `amnis.init` -> `/etc/init.d/amnis && /etc/init.d/amnis enable`.
2. **Headless Setup & Live Doctor**: `amnis setup --preset /tmp/preset.json` -> `amnis doctor` must report **5/5 PASS** (including `[5/5] Tunnel Egress Trace` via `SO_BINDTODEVICE` without `curl`).
3. **DNS Snooping & `AAAA=0` (from `VM 919`)**: `dig @192.168.1.1 youtube.com A`, `dig +tcp @192.168.1.1 youtube.com A`, `dig @192.168.1.1 youtube.com AAAA` (empty), and verify `nft list set inet amnis amnis_unlock` contains the resolved IPv4 addresses.
4. **VPN vs Direct Split Routing (from `VM 919`)**: flush client DNS cache (`resolvectl flush-caches`), verify `curl https://www.youtube.com/` succeeds (~940 KB) and increases `awg0` `rx_bytes` on `VM 918`, while `curl https://example.com/` leaves `awg0` `rx_bytes` delta at `0`.
5. **Site-to-Site + Split-DNS + Anti-Lockout**: verify `amnis route add 192.168.1.0/24` is rejected; add `10.77.0.0/24` + `amnis dns zone add corp.internal 10.77.0.1:53` -> verify `dig app.corp.internal` = `10.77.0.1` and `curl http://app.corp.internal:8080/` returns `AMNIS_S2S_OK`.
6. **Per-Device MAC Policies & `HostDiscovery`**: verify `amnis devices list --json` discovers `VM 919` with zero WAN neighbor leaks; set `full` policy and confirm `example.com` traverses `awg0`; reset back to `split`.
7. **WebUI Zero-Trust**: `amnis webui enable --port 9780` -> HTTP `200` from `VM 919` (`http://192.168.1.1:9780/`), connection refused from WAN.
8. **`fw4 reload` & Software Flow Offloading**: run `/etc/init.d/firewall reload`, then enable `uci set firewall.@defaults[0].flow_offloading='1' && uci commit firewall && /etc/init.d/firewall reload` -> verify `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` is automatically included and both S2S and VPN HTTPS continue passing over `awg0`.
9. **Anti-Blackhole, Footprint & Cold Reboot**: capture `VmRSS` (`/proc/$pid/status`); run `amnis stop` and confirm stock `dnsmasq` answers immediately and `table inet amnis` is gone; `amnis start && reboot` and confirm `procd` brings Amnis back to **5/5 `amnis doctor` PASS**.
10. **Zero-Drift Uninstall**: `amnis uninstall --full --yes` -> confirm `table inet amnis` and `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` are absent and stock `dnsmasq` remains healthy.

---

## Step 5 — Destroy Temporary PVE VMs

```bash
ssh pve bash -s <<'REMOTE'
set -eu
for vmid in 911 912 913 918 919; do
  if qm status "$vmid" >/dev/null 2>&1; then
    qm stop "$vmid" --skiplock 1 >/dev/null 2>&1 || true
    qm destroy "$vmid" --destroy-unreferenced-disks 1 --purge 1
  fi
done
rm -rf /tmp/amnis-openwrt-lab /mnt/amnis-owrt
qm list
REMOTE
```

---

## See Also

- [ADR-0001: OpenWrt Monorepo Target](../adr/0001-openwrt-monorepo-target.md)
- [Hardware Validation Pipeline (Keenetic)](hardware-validation-pipeline.md)
- [Amnis Architecture](../explanation/amnis-architecture.md)
