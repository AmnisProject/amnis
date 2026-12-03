---
description: "How MediaTek PPE, HWNAT, and Filogic WED interact with Amnis CONNMARK PBR and AmneziaWG 3.1+ Mode A on Keenetic routers."
---

# Hardware Acceleration Research: MediaTek PPE, HWNAT & WED

## 1. Executive Summary

Keenetic routers rely on MediaTek's proprietary packet acceleration engines (**PPE**, **HWNAT**, and **WED**) to sustain gigabit LAN/WAN and Wi-Fi 6 throughput on embedded CPUs. Amnis is specifically designed to **preserve hardware acceleration for direct WAN traffic** while selectively diverting matched flows through **AmneziaWG 3.1+ Mode A** via `ipset` + `CONNMARK 0x64/0xff` + PBR Table `100`.

---

## 2. MediaTek Acceleration Engines

### 2.1. PPE (Packet Processing Engine) & HWNAT
- Offloads established IPv4/NAT/routing flows from the CPU directly into the MediaTek silicon Forwarding Optimization Engine (FOE).
- **Critical Interaction**: Plain per-packet `iptables -j MARK` is lost once a flow is offloaded to PPE.
- **Amnis Solution**: Use **`CONNMARK`** (`--set-xmark 0x64/0xff` on `amnis_unlock` dst match, `--restore-mark --nfmask 0xff --ctmask 0xff` on `PREROUTING`), combined with Keenetic-native interfaces where available.
- **Hybrid Offloading Rule**: Never disable global hardware PPE (`ppe hardware`). Keep non-VPN WAN traffic offloaded at line speed (1 Gbps) so CPU cycles remain dedicated to ChaCha20-Poly1305 encryption for VPN-routed flows only.

### 2.2. WED (Wireless Ethernet Dispatcher)
- Present on MediaTek **Filogic 820/830** (`MT7981` / `MT7986`, e.g., KN-1012).
- Offloads Wi-Fi <-> Ethernet bridging directly in hardware, keeping Wi-Fi client latency sub-millisecond even when Split Wi-Fi (`br2`) is active.

---

## 3. AmneziaWG 3.1+ Acceleration & MTU Discipline

ChaCha20-Poly1305 encryption runs on the CPU (ARMv8 NEON / MIPS32), while outer UDP transport and direct WAN traffic benefit from PPE/SFE:

- **No Hardware Fragmentation**: MediaTek PPE cannot fragment oversized packets in silicon. Amnis enforces conservative tunnel MTU (`1324` on userspace `awg0`) so AmneziaWG 3.1+ Mode A padding (`ContentPaddingAddition` + `RandomTrailers`) + PPPoE headers never exceed WAN MTU `1492`/`1500`.
- **`iptables` + `ipset` Mandate**: KeeneticOS 4.x/5.x MediaTek PPE drivers hook directly into legacy `iptables` (`mangle`/`nat`/`filter`). `nftables` is not used in production.

---

## 4. Platform Transport Matrix

| Platform | SoC / Arch | KeeneticOS | AWG 3.1+ Data Plane | Acceleration Notes |
| :--- | :--- | :--- | :--- | :--- |
| **KN-1011** (Giga) | MT7621A (`mipsle`) | 4.x – 5.1 | Userspace `amneziawg-go` 3.1+ (`awg0`) | Global PPE kept enabled for direct WAN; VPN flows routed via `CONNMARK 0x64/0xff` -> `awg0`. |
| **KN-1811** (Ultra) | MT7986 (`arm64` Filogic 830) | 5.2+ | Native Kernel RCI `.wireguard.asc` (`nwg0`) | Kernel WireGuard/AWG 3.1+ path with ARM64 crypto throughput + Filogic 830 PPE/WED for direct WAN. |
| **KN-1012** (Giga) | MT7981B (`arm64` Filogic 820) | 5.2+ | Native Kernel RCI `.wireguard.asc` (`nwg0`) | Filogic 820 WED + ARM64 native kernel path. |

---

## 5. Empirical Findings & Resolved Pitfalls

- **Plain `MARK` Bypass**: Using `-j MARK` without `CONNMARK` caused return/subsequent packets to lose their PBR mark on MT7621/MT7622/MT7986 under PPE, breaking connections after the first handshake. Resolved permanently via `CONNMARK 0x64..0x73/0xff`.
- **Global PPE Disable Regression**: Disabling HWNAT globally on KN-1011 starved the MT7621A CPU during regular downloads and degraded VPN throughput. Keeping PPE enabled globally and selectively marking only `amnis_unlock` flows preserves gigabit WAN alongside stable VPN performance.
- **FastNAT `iptables` Counter Blind Spot vs `/proc/net/nf_conntrack`**: Empirical testing on KN-1811 (`ppe hardware` + `ppe software` enabled) showed that `iptables -t filter` (`AMNIS_ACCT`) misses offloaded `[FASTNAT] [RTCACHE]` packets, whereas `/proc/net/nf_conntrack` keeps updating `bytes=` and `mac=` accurately for `mark=100..115` (~96.2% match against `nwg0` RX/TX at ~0.15–0.2% CPU). Amnis therefore uses `ConntrackAccountant` as its primary per-device VPN traffic meter without disabling PPE.

---

## See Also

- [Hardware Profiles](hardware-profiles.md)
- [Ironclad PBR Orchestration](../explanation/ironclad-pbr-orchestration.md)
- [TSPU & AmneziaWG 3.1+ Analysis](tspu-and-awg31-analysis.md)
