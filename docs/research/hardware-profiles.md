# Keenetic Hardware Profiles & Platform Internals

Consolidated empirical hardware and KeeneticOS platform profiles captured from reference test devices.

---

## 1. Reference Device Matrix

| Property | Keenetic Giga (`KN-1011`) | Keenetic Giga (`KN-1012`) | Keenetic Ultra (`KN-1811`) |
| :--- | :--- | :--- | :--- |
| **SoC** | MediaTek MT7621A | MediaTek MT7981B (Filogic 820) | MediaTek MT7986 (Filogic 830) |
| **CPU** | MIPS32 24Kc, 2C/4T @ 880 MHz | ARM Cortex-A53, 2C @ 1.3 GHz | ARM Cortex-A53, 4C @ 2.0 GHz |
| **Go Target** | `linux/mipsle` (`GOMIPS=softfloat`) | `linux/arm64` | `linux/arm64` |
| **Toolchain** | Tailscale Go 1.27.4 (`CGO_ENABLED=0`) | Go 1.27.4 + Zig CC (`musl`) | Go 1.27.4 + Zig CC (`musl`) |
| **RAM** | 512 MB DDR3 (budget baseline: 128 MB class) | 512 MB | 512 MB DDR4 |
| **Flash** | 128–256 MB | 256 MB | 256 MB (~103 MB `/storage`) |
| **Linux Kernel** | 4.9.x | 4.9.x / 5.4.x | 4.9.x |
| **HW Offload** | `hwnat`, `ppe` | `hwnat`, `ppe`, `wed` | `hwnat`, `ppe`, `wed` |
| **DNS Bridge Workers** | `12` (512 KB UDP socket buffer) | `32` (4 MB UDP socket buffer) | `32` (4 MB UDP socket buffer) |

---

## 2. KeeneticOS Firmware Observations

### 2.1 KeeneticOS 4.x vs 5.x Differences
- **Native AmneziaWG 3.1+ Mode A**: Available natively via RCI `.wireguard.asc` starting in **KeeneticOS 5.2+**. On KeeneticOS `< 5.2` (including 4.3.x, 5.0.x, 5.1.x), Amnis automatically runs `UserspaceProvisioner` over `/dev/net/tun` (`awg0`) with `/opt/bin/amneziawg-go` v3.1+.
- **RCI Endpoint Compatibility**: Early 5.0.x builds (observed on KN-1011 5.0.7 and KN-1012 5.0.4) retained 4.x RCI paths (`show/dns-proxy` instead of `show/ip/dns/proxy`). Amnis relies on stable `/rci/` endpoints (`show/version`, `show/interface`, `show/ip/policy`, `interface`, `dns-proxy`, `opkg/dns-override`, `system/configuration/save`) verified across both 4.x and 5.x.
- **Session Locks (`400` / `503`)**: Concurrent NDM configuration mutations or shell sessions can return transient "Session Busy" errors or HTTP `503`. `rci.Client` retries with linear backoff and inspects 200-OK payloads for embedded NDM error status objects.
- **Interface Name Mapping**: NDM logical IDs (`Bridge0`, `Bridge2`, `Amnis_warp`) map to Linux kernel devices (`br0`, `br2`, `nwg<index>`). `NativeProvisioner` resolves the exact `nwg<index>` via `GetInterfaces` and waits for `RTM_NEWLINK` before programming Netlink PBR.

### 2.2 Entware & Kernel 4.9 Constraints
- **Data Plane**: `iptables` + `ipset` (`hash:net`, netlink protocol v6, revision 1) is the universal data plane. `nftables`, `io_uring`, eBPF, and XDP are unavailable on stock Kernel 4.9.
- **TUN Module**: On routers where `/dev/net/tun` is not pre-created, `UserspaceProvisioner` loads `/lib/modules/$(uname -r)/tun.ko` via `insmod`/`modprobe`.
- **Coexistence with Legacy Policies**: Many routers already carry third-party NDM policies (e.g. `Policy0` mark `ffffaaa`) or KVAS chains (`KVAS_DNS`, `KVAS`). Amnis isolates its data plane in the lower 8 bits (`fwmark 0x64/0xff`, `table 100`, `priority 90`) and detects KVAS conflicts during `keenetic.RunAudit`.

---

## 3. Performance & Memory Characteristics

- **Amnis Daemon Footprint**: ~15 MB VmRSS (~2–4 MB Go heap) with lazy Radix-Tree leaf allocation and `GODEBUG=asyncpreemptoff=1` on `mipsle`.
- **Userspace `amneziawg-go` Tuning**: Spawned with `WG_PROCESS_FOREGROUND=1`, `GOGC=200`, `GOMEMLIMIT=24MiB`.
- **Expected Tunnel Throughput (ChaCha20-Poly1305)**:
  - **KN-1011 (`MT7621` MIPSle)**: ~30–50 Mbps (CPU-bound crypto).
  - **KN-1012 / KN-1811 (`MT7981`/`MT7986` ARM64)**: ~200–500 Mbps (higher with native kernel AWG + PPE offload).

## See Also
- [MIPS Compatibility Standard](../reference/mips-compatibility-standard.md)
- [MIPS Stabilization Chronicle](mips-stabilization-chronicle.md)
- [Hardware Acceleration (PPE / WED)](hardware-acceleration-ppe-wed.md)
- [Keenetic RCI Ultimate Specification](../reference/keenetic-rci-ultimate-spec.md)
