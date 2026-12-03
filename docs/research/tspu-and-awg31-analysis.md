# Transport Security: TSPU DPI Analysis & AmneziaWG 3.1+ Mode A

This document explains why Amnis strictly mandates **AmneziaWG 3.1+ Mode A** and rejects both legacy WireGuard / AmneziaWG `< 3.1` and heavyweight TCP proxy engines on embedded Keenetic routers.

---

## 1. Why Legacy WireGuard & AmneziaWG `< 3.1` Fail Against TSPU

Standard WireGuard and early AmneziaWG (`1.0`, `1.5`, `2.0`) rely on fixed framing characteristics that modern stateful TSPU DPI appliances reliably classify and drop:

1. **Unencrypted Outer Headers**: Even with static or ranged `H1`–`H4` magic values, outer header offsets and message-type structures remain statistically distinguishable across multi-packet flows.
2. **Predictable Handshake & Data Lengths**: Fixed `S1`–`S4` padding adds a constant offset without randomizing per-packet payload length distributions or trailing entropy.
3. **Active Cookie & Timer Probing**: Standard WireGuard cookie-reply responses and deterministic rekey/keepalive intervals (`120s` / `5s` / `180s`) allow active DPI probes to confirm WireGuard endpoints and blackhole traffic.

---

## 2. The AmneziaWG 3.1+ Mode A Mandate

Amnis enforces **AmneziaWG 3.1+ Mode A** in `pkg/parsers/validate.go` and `pkg/parsers/validate_obfs.go`. Every imported profile (`.conf` or `vpn://`) must provide valid 32-byte keys, a single peer, and AWG 3.1+ Mode A parameters:

| Parameter | Protection Mechanism |
| :--- | :--- |
| **`HeaderProtectionKey`** | ChaCha20 cryptographic obfuscation of outer WireGuard headers (32-byte base64 or 64-char hex). |
| **`ContentPaddingAddition`** | Dynamic per-packet payload padding range (`min-max`) defeating length-histogram classifiers. |
| **`RandomTrailers`** | Appends randomized trailing bytes to transport packets. |
| **`DisableCookies`** | Suppresses fingerprintable cookie-reply packets against active probing. |
| **Dynamic Timers** | Randomized ranges for `RekeyAfterTime`, `RekeyTimeout`, `RejectAfterTime`, `KeepaliveTimeout`, and `MaxHandshakeAttempts`. |
| **`I1`–`I5` CPS Signatures** | Custom Packet Signatures mimicking legitimate UDP protocols (QUIC, DNS, STUN/DTLS) prior to handshake. |
| **`Jc`, `Jmin`, `Jmax`, `S1`–`S4`, `H1`–`H4`** | Junk packet burst, handshake padding, and disjoint header ranges validated for bounds and non-overlap. |

---

## 3. Why Amnis Dropped TCP Proxy Engines (Empirical Trade-offs)

Early prototypes (Dec 2025 – Feb 2026) evaluated transparent TCP/UDP proxy cores before converging on the current pure-Go + AmneziaWG 3.1+ architecture:

1. **Glider (`nadoo/glider`)**: Demonstrated the value of DNS "lazy filling" into kernel `ipset`, but relied on `O(N)` linear CIDR scans and `SO_ORIGINAL_DST` endianness pitfalls on MIPS without modern stealth transports.
2. **Xray-core**: Massive dependency graph and 30–50 MB idle RAM footprint made it unsuitable for 128 MB MIPS routers.
3. **sing-box**: Lighter than Xray-core (~15–20 MB), yet still required running a second full userspace TCP/IP stack alongside Keenetic NDM — bypassing MediaTek PPE hardware offloading and doubling memory pressure.

**Conclusion**: Combining a tiny, zero-dependency Go DNS micro-proxy (`127.0.0.1:9753`) + Netlink `ipset` (`amnis_unlock`) + `CONNMARK` PBR (`table 100`) with **AmneziaWG 3.1+ Mode A** (native kernel on KeeneticOS >= 5.2, userspace `amneziawg-go` 3.1+ on `< 5.2`) delivers DPI resistance within a ~15 MB RAM budget while preserving full KeeneticOS integration.

## See Also
- [Amnis Architecture](../explanation/amnis-architecture.md)
- [Hardware Profiles](hardware-profiles.md)
- [Ironclad PBR Orchestration](../explanation/ironclad-pbr-orchestration.md)
