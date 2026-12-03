# Ironclad PBR Orchestration

The Ironclad Policy-Based Routing (PBR) Orchestrator redirects selected traffic — matched via DNS snooping or ULM L3 CIDR lists — through the active AmneziaWG 3.1+ tunnel while preserving local LAN connectivity, hardware acceleration stability, and leak protection.

---

## 1. Canonical Kernel Constants

Defined as the Single Source of Truth in `internal/core/config/types.go`:

| Parameter | Canonical Value | Purpose |
| :--- | :--- | :--- |
| **`fwmark` / `CONNMARK`** | `0x64..0x73` (mask `0xff`, `route_id 1..16`) | Marks VPN-bound flows across up to 16 profiles without clobbering NDM/IntelliQoS upper bits. |
| **Routing Tables** | `100..115` | Dedicated Linux routing tables (`< 255` for Kernel 4.9) with tunnel default route and `PROHIBIT` kill-switch. |
| **`ip rule` Priorities** | `90..105` | Preempt standard Keenetic NDM policy rules and `main` (`32766`). |
| **Kernel IPSets** | `amnis_unlock`, `amnis_unlock_2..16` (`hash:net`, `maxelem 131072`) | Store both DNS-resolved `/32` IPv4 addresses and ULM L3 CIDR ranges per profile. |
| **DNS Bridge Port** | `127.0.0.1:9753` (UDP + TCP) | Loopback listener targeted by `/opt/etc/ndm/netfilter.d/100-amnis-dns`. |

---

## 2. Mangle Plane (`AMNIS_MANGLE`)

`FirewallManager` (`internal/platform/netstack/firewall_manager.go`) creates and maintains an idempotent custom chain `AMNIS_MANGLE` hooked into both:
1. **`PREROUTING`** (scoped to `-i <anchorBridge>`, e.g. `br0` or `br2`) — handles transit traffic from LAN clients.
2. **`OUTPUT`** — handles traffic originated on the router itself.

### Rule Order inside `AMNIS_MANGLE`
1. **Local & Multicast Bypass (`RETURN`)**:
   - `-d 10.0.0.0/8 -j RETURN`
   - `-d 172.16.0.0/12 -j RETURN`
   - `-d 192.168.0.0/16 -j RETURN`
   - `-d 224.0.0.0/4 -j RETURN`
   This guarantees local NAS, printers, router WebUI, and Split Wi-Fi (`br2`) <-> Main LAN (`br0`) traffic never enters routing table `100`.
2. **Restore Connection Mark**:
   - `-j CONNMARK --restore-mark --nfmask 0xff --ctmask 0xff`
3. **Per-Device MAC Policies (`AMNIS_DEVICES`)**:
   - Evaluated via `iptables -m mac --mac-source` (with automatic `ipset hash:ip` fallback if `xt_mac` is unavailable): `Direct Only` returns early (skipping VPN marks), `Full VPN (route_id N)` marks all non-RFC1918 traffic with `0x64+N-1`, and `Split` falls through to IPSet matching.
4. **Match IPSet & Mark New Flows**:
   - `-m mark --mark 0x0/0xff -m set --match-set amnis_unlock[_N] dst -j MARK --set-xmark 0x64..0x73/0xff`
5. **Persist Connection Mark**:
   - `-m mark ! --mark 0x0/0xff -j CONNMARK --save-mark --nfmask 0xff --ctmask 0xff`

### Companion Filter Chains & FastNAT-Safe Accounting
- **VPN-Scoped QUIC Block (`filter/AMNIS_QUIC`)**: When `network.block_quic` is enabled, `FORWARD -p udp --dport 443 -j AMNIS_QUIC` rejects VPN-marked flows (`! --mark 0x0/0xff`) with `--reject-with icmp-port-unreachable` (fallback `DROP`), forcing HTTP/3 apps (SmartTube/AndroidTV) to fall back to TCP/HTTP2 where `TCPMSS` clamping applies cleanly while leaving Direct WAN untouched.
- **Per-Device VPN Accounting (`ConntrackAccountant` + `AMNIS_ACCT`)**: KeeneticOS FastNAT/PPE bypasses `filter/FORWARD` rules for offloaded flows, so `internal/core/devices/conntrack_acct.go` samples `/proc/net/nf_conntrack` (`mark=100..115`) every 5 s to aggregate per-MAC VPN RX/TX bytes at ~96–99% accuracy with PPE enabled (`AMNIS_ACCT` serves as automatic fallback when `nf_conntrack` is unavailable).

### Why `CONNMARK` with Mask `0xff`?
MediaTek hardware offloading (PPE / WED) can drop ephemeral packet marks (`-j MARK`) on fast-path packets, while KeeneticOS NDM uses upper bits of the 32-bit `fwmark` for its own connection policies and QoS. Using `--nfmask 0xff --ctmask 0xff` restricts Amnis strictly to the lowest 8 bits while keeping every packet of an established flow bound to `0x64`.

---

## 3. Routing Table `100` & Prohibit Kill-Switch

`PBRManager` (`internal/platform/netstack/pbr_manager.go`) programs the kernel exclusively through `github.com/vishvananda/netlink`:
1. **Policy Rule**: `ip rule add fwmark 0x64/0xff table 100 priority 90`.
2. **Baseline Kill-Switch**: `ip route replace prohibit default table 100 metric 100` (`RTN_PROHIBIT`).
3. **Active Tunnel Route**: `ip route replace default dev <nwgX|awg0> table 100 metric 10`.

If the VPN link goes down and the kernel deletes the `metric 10` device route, marked `0x64` packets hit the `metric 100` `PROHIBIT` route rather than falling through to the `main` ISP WAN table — preventing silent IP leaks.

---

## 4. Split Wi-Fi (`br2`) Inter-Segment Isolation

When an operator selects a dedicated Split Wi-Fi segment in `amnis setup`:
- RCI provisions an unused Keenetic Bridge segment (automatically chosen via `selectFreeBridge`) with its own SSID, WPA2 key, DHCP pool, and `mDNS reflector` / `IGMP downstream`.
- `FirewallManager` binds `PREROUTING -i br2 -j AMNIS_MANGLE` and inserts bidirectional `FORWARD` rules (`br2 <-> br0`) so clients on Split Wi-Fi reach local servers on `br0` directly while matched internet destinations traverse the AmneziaWG 3.1+ tunnel.

---

## 5. Self-Healing Reconciliation

KeeneticOS NDM periodically reloads `iptables` rules during WAN/DHCP/Wi-Fi events. Two coordinated mechanisms keep the data plane intact without disrupting active tunnels:
- **`supervisor.Reconciler` (every 45 s)**: Checks `PBRManager.Status()` via Netlink. When table `100` or priority `90` rule is missing, it invokes in-place `PBRRecoverer.ReconcilePBR(ctx)` on the VPN provisioner (re-applying PBR + NAT masquerade without restarting `amneziawg-go` or recreating the RCI tunnel).
- **`runPeriodicMaintenance` (every 60 s)**: Verifies `amnis_unlock` (`hash:net`) exists (re-creating and re-injecting ULM L3 CIDRs if flushed) and ensures `AMNIS_MANGLE` rules remain installed.

## See Also
- [Amnis Architecture](amnis-architecture.md)
- [IPSet Netlink Realization](../research/ipset-netlink-realization.md)
- [Hardware Acceleration (PPE / WED)](../research/hardware-acceleration-ppe-wed.md)
- [MIPS Compatibility Standard](../reference/mips-compatibility-standard.md)
