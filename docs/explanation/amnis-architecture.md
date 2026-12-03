# Amnis Architecture

Amnis (Latin for *"stream"*) is a single-binary, policy-based VPN routing and DNS micro-proxy daemon built specifically for Keenetic routers running Entware (`/opt`) on Linux Kernel 4.9+.

It replaces fragile shell-script wrappers and bloated monolithic proxy suites with a deterministic Go engine that speaks **HTTP JSON RCI** to KeeneticOS (`127.0.0.1:79`) and **Linux Netlink (`vishvananda/netlink`) + `iptables`/`ipset`** directly to the kernel.

---

## 1. Architectural Pillars

### 1.1 Strict AmneziaWG 3.1+ Mode A Mandate
Amnis **exclusively supports AmneziaWG 3.1+ Mode A** and strictly rejects legacy WireGuard as well as AmneziaWG `< 3.1` (`1.0`, `1.5`, `2.0`). See [TSPU & AmneziaWG 3.1+ Analysis](../research/tspu-and-awg31-analysis.md) for the DPI rationale.

Three transport provisioning paths are supported automatically (all supporting optional non-destructive **Cascade Relay** via `EffectiveEndpoint()`):
- **Native RCI Path (KeeneticOS >= 5.2)**: `NativeProvisioner` (`internal/core/vpn/native_provisioner.go`) provisions an `Amnis_*` WireGuard/AWG interface via HTTP RCI `/rci/interface` with all 31 Mode A `.wireguard.asc` attributes (`Jc`, `Jmin`, `Jmax`, `S1`–`S4`, `H1`–`H4`, `I1`–`I5`, `HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`, and dynamic timers), leveraging KeeneticOS kernel integration and MediaTek PPE/WED hardware offload.
- **System Tunnel Path (KeeneticOS 5.2+ Router-Owned)**: `SystemProvisioner` binds to an existing Keenetic-configured `WireguardX` (`nwgX`) interface, applying PBR/mangle rules and liveness probing without deleting or recreating the router-managed tunnel. Optional Cascade Relay is also supported via RCI `ExecuteRaw`, preserving `relay.orig_endpoint` for clean rollback when disabled.
- **Userspace UAPI Path (KeeneticOS < 5.2)**: `UserspaceProvisioner` (`internal/core/vpn/userspace_provisioner.go`) ensures `/dev/net/tun`, verifies the `header_protection_key` Mode A marker in `/opt/bin/amneziawg-go` via a 32 KB streaming scan, spawns `amneziawg-go` on `awg0` with a dedicated lifecycle context and handshake freshness watchdog (`supervisor.SelfHealer`), applies configuration via UNIX socket UAPI (`/var/run/amneziawg/awg0.sock`) with strict `errno=0` verification, and configures link MTU, NAT masquerade, and PBR.

### 1.2 Built-In DNS Micro-Proxy (`127.0.0.1:9753`, UDP + TCP)
`AmnisDNSBridge` (`internal/core/dns/`) operates as a zero-dependency UDP and TCP DNS snooping micro-proxy:
- **NDM Netfilter Hook**: `/opt/etc/ndm/netfilter.d/100-amnis-dns` redirects UDP and TCP port 53 from the protected bridge (`br0` or Split Wi-Fi `br2`) to `127.0.0.1:9753` with a `! -s 127.0.0.0/8` loopback guard.
- **Synchronous IPSet Injection**: When a queried domain matches the active ULM Radix-Tree (with `routeID != ulm.RouteBypass`), resolved IPv4 `A` records are injected synchronously into the kernel `amnis_unlock` (`hash:net`) set with a 200 ms timeout **before** the DNS answer is sent to the client — eliminating first-packet WAN leaks.
- **IPv6 Leak Suppression**: When `network.disable_ipv6` is enabled, `AAAA` queries receive an immediate empty `NOERROR` reply (`NODATA`).
- **Fail-Safe Upstream Chain**: Relays to `dns.local_upstream` (e.g. AdGuard Home) or NDM DoH (`127.0.0.1:53`) with strict DNS transaction ID verification. If a custom `local_upstream` times out, Amnis fails over to local NDM DoH (`127.0.0.1:53`). Direct plaintext fallback (`1.1.1.1:53`) is **disabled by default** (`dns.allow_plaintext_fallback: false`).

### 1.3 Universal List Manager (ULM): L7 Radix-Tree + L3 CIDR Sync
`internal/core/ulm/` ingests remote and local unlock lists through the SSRF-hardened **AST Guard** (`internal/platform/network/`):
- **L7 Domain Matching**: A reversed-label Radix-Tree with lazy child allocation (`nil` leaf maps) performs zero-allocation longest-suffix matching on 128 MB MIPS routers.
- **L3 CIDR Direct Injection**: IPv4 CIDRs and bare IPv4 addresses are stored in `L3Engine` and batch-injected directly into `amnis_unlock` (`hash:net`) on both `Boot()` and every `RefreshAll()` cycle.
- **Shadow Cache & Atomic Swaps**: Provider lists are streamed via `io.TeeReader` to `/opt/var/amnis/cache/<id>.bin` and swapped atomically via `atomic.Pointer[Engine]`, preserving the active index if all remote sources fail.

### 1.4 Ironclad Data Plane, Per-Device Policies & Optional WebUI
- **Canonical Multi-Profile Kernel Parameters** (`internal/core/config/types.go`):
  - `fwmark` / `CONNMARK`: `0x64..0x73` (mask `0xff`, mapped deterministically to `route_id 1..16`)
  - Routing Tables: `100..115` · `ip rule` Priorities: `90..105`
  - Kernel IPSets: `amnis_unlock`, `amnis_unlock_2..16` (`hash:net`, `maxelem 131072`)
  - DNS Bridge: `127.0.0.1:9753` (UDP + TCP) · Optional WebUI: `br0:9780` (`OFF` by default)
- **RFC1918 & Multicast Bypass**: `AMNIS_MANGLE` returns immediately for `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, and `224.0.0.0/4`, keeping local LAN devices reachable from both `br0` and Split Wi-Fi (`br2`).
- **Per-Device Policies & FastNAT-Safe VPN Accounting**: RCI `show ip hotspot` discovers LAN devices; `AMNIS_DEVICES` enforces per-MAC `Split` / `Full VPN` / `Direct Only` rules (`iptables -m mac --mac-source` with automatic `ipset hash:ip` fallback). Per-device VPN RX/TX traffic is sampled every 5 s by `ConntrackAccountant` (`internal/core/devices/conntrack_acct.go`) directly from `/proc/net/nf_conntrack` (`mark=100..115`, ~96–99% accuracy with Keenetic FastNAT/PPE enabled and ~0.15–0.2% CPU), with `AMNIS_ACCT` retained as an automatic fallback.
- **VPN-Scoped QUIC Blocking (`AMNIS_QUIC`)**: When `network.block_quic` is enabled, `filter/AMNIS_QUIC` rejects `UDP/443` (`icmp-port-unreachable`, fallback `DROP`) strictly for VPN-marked flows (`0x64..0x73/0xff`), forcing HTTP/3 apps (such as SmartTube/AndroidTV) onto TCP/HTTP2 with PMTU clamping without affecting Direct WAN.
- **Opt-In Control API & Embedded WebUI**: `internal/platform/api/` (stdlib `net/http`, `bcrypt` cost 10, CSRF, SSE DNS Inspector, async service restart/pause/resume, 1-click OTA update, SSRF-safe list preview) serves an embedded `72 KB` gzip Svelte 5 SPA (`web/` -> `internal/platform/webui/`) strictly on the LAN bridge when enabled (`webui.enabled: false` by default).

---

## 2. System Topology

```mermaid
flowchart TB
    subgraph SCOPE["Protected Segment (br0 Main LAN or br2 Split Wi-Fi)"]
        CLIENT["Client Device"]
    end

    subgraph DAEMON["Amnis Daemon (/opt/sbin/amnis)"]
        DNAT["NDM Hook 100-amnis-dns\nUDP+TCP :53 -> 127.0.0.1:9753"]
        BRIDGE["AmnisDNSBridge (:9753)\nAAAA Guard + ULM Radix Match"]
        ULM["ULM Coordinator\nL7 Radix + L3 CIDR Engine"]
        UPSTREAM["NDM DoH (127.0.0.1:53)\nor Local AGH Upstream"]
        SUP["Supervisor + Reconciler\nIn-Place PBR Recovery & Telemetry"]
    end

    subgraph KERNEL["Linux Kernel 4.9+ Netfilter & Netlink"]
        IPSET[("ipset: amnis_unlock\n(hash:net, maxelem 131072)")]
        MANGLE["AMNIS_MANGLE\n1. RFC1918 & 224.0.0.0/4 -> RETURN\n2. CONNMARK --restore-mark (0xff)\n3. match-set amnis_unlock -> MARK 0x64\n4. CONNMARK --save-mark (0xff)"]
        PBR["ip rule pref 90\nfwmark 0x64/0xff -> table 100"]
    end

    subgraph EGRESS["Egress Planes"]
        LAN["Main LAN (br0)"]
        AWG["AmneziaWG 3.1+ Mode A\n(nwgX Native / awg0 Userspace)"]
        WAN["ISP Direct WAN"]
    end

    CLIENT -->|"DNS :53"| DNAT --> BRIDGE --> UPSTREAM
    BRIDGE -->|"Sync A-record inject (200ms)"| IPSET
    ULM -->|"Boot & 6h L3 CIDR batch"| IPSET
    SUP -.->|"Reconcile PBR / Mangle"| MANGLE
    CLIENT -->|"Outbound Packet"| MANGLE
    IPSET -.-> MANGLE
    MANGLE -->|"RFC1918"| LAN
    MANGLE -->|"fwmark 0x64"| PBR --> AWG
    MANGLE -->|"Unmarked"| WAN
```

---

## 3. Control-Plane / Data-Plane Handshake

```mermaid
sequenceDiagram
    participant P as NativeProvisioner
    participant R as Keenetic RCI (127.0.0.1:79)
    participant K as Linux Kernel (RTNETLINK)
    participant NS as Netstack PBRManager

    P->>R: POST /rci/interface (Amnis_<name> + AWG 3.1 ASC)
    R-->>P: 200 OK (asynchronous NDM creation)
    P->>K: WaitInterface(nwgX) via RTM_NEWLINK
    K-->>P: Link UP confirmed
    P->>NS: PBR.Apply(table=100, fwmark=0x64/0xff, pref=90, dev=nwgX)
    NS->>K: AddRule + AddRoute (default dev nwgX + prohibit fallback)
```

---

## 4. Clean Architecture Package Map

| Layer | Package | Responsibility |
| :--- | :--- | :--- |
| **CLI** | `cmd/amnis/` | Lazy `App` container, subcommands (`setup`, `start`, `status`, `doctor`, `probe`, `devices`, `webui`, `vpn`, `ulm`, `dns`, `service`, `update`, `collect`, `uninstall`, `version`). |
| **Testbench** | `cmd/amnis-testbench/` | SSH-driven hardware validation runner with SOPS decryption and SHA-256 verification. |
| **Core Domain** | `internal/core/config/` | Canonical constants, schema validation, deep `Clone()`, atomic JSON persistence. |
| **Core Domain** | `internal/core/setup/` | Unified setup & provisioning engine shared by CLI Dual Wizard, JSON presets, and WebUI. |
| **Core Domain** | `internal/core/devices/` | RCI `show ip hotspot` LAN tracker, per-MAC policy state, and FastNAT-safe `/proc/net/nf_conntrack` `ConntrackAccountant` (`AMNIS_ACCT` fallback). |
| **Core Domain** | `internal/core/dns/` | Pure UDP+TCP DNS micro-proxy with `IP -> MAC` device policy lookup, `MatchWithSource`, and latency/upstream telemetry (zero `rci`/`netstack` imports). |
| **Core Domain** | `internal/core/ulm/` | ULM 2.0 catalog (`lists/catalog.yaml`), Lazy Radix-Tree (`RouteBypass` precedence), multi-format normalizer (`v2fly`/`dnsmasq`/Clash/GitHub `blob->raw`), L3 CIDR engine, SHA-256 OTA feed, shadow cache. |
| **Core Domain** | `internal/core/vpn/` | `NativeProvisioner` (RCI), `SystemProvisioner` (router-owned + RCI Relay), `UserspaceProvisioner` (`amneziawg-go` UAPI), Cascade Relay (`orig_endpoint` rollback), encrypted-permission `Store`. |
| **Core Domain** | `internal/core/supervisor/` | Critical payload lifecycle with rollback, health prober, `awg0` handshake freshness watchdog, and `PBRRecoverer`. |
| **Core Domain** | `internal/core/telemetry/` | Lock-free `Hub`, ring-buffer history, `/proc` system provider, IPSet/VPN/device providers (MIPS32-aligned structs). |
| **Platform** | `internal/platform/api/` | Opt-in LAN-only Control API (`br0:9780`), `bcrypt` auth, CSRF, SSE DNS Inspector, async restart/pause/resume, OTA updates, SSRF-safe list preview, and hot-apply endpoints. |
| **Platform** | `internal/platform/webui/` | `//go:embed` bridge serving the `72 KB` gzip Svelte 5 SPA built from `web/`. |
| **Platform** | `internal/platform/atomicfs/` | Crash-safe `CreateTemp -> Chmod -> Write -> Sync -> Close -> Rename -> DirSync`. |
| **Platform** | `internal/platform/keenetic/` | KeeneticOS audit, numeric version check, streaming binary marker scan, NDM hook generator, RCI DNS snapshot/restore, KVAS purge. |
| **Platform** | `internal/platform/netstack/` | Unified `vishvananda/netlink` manager (Netlink IPSet `hash:net`, LinkMonitor, PBRManager, FirewallManager). |
| **Platform** | `internal/platform/rci/` | HTTP RCI client with session-busy retry, 200-OK NDM error inspection, and Split Wi-Fi provisioning. |
| **Platform** | `internal/platform/network/` | AST Guard (SSRF, redirect, size caps, symlink-safe local path validation). |
| **Platform** | `internal/platform/logger/` | Logfmt-only `slog.NewTextHandler`, 2 MB `RotatingWriter`, split query log, `crypto/rand` trace IDs. |
| **Platform** | `internal/platform/tui/` | Zero-dependency native ANSI Setup Wizard, JSON Preset setup, and `status` dashboard. |
| **Parsers** | `pkg/parsers/` | Strict AmneziaWG 3.1+ Mode A INI & `vpn://` (Qt zlib) parser with fuzz-tested validation. |
| **Meta Guards** | `internal/meta/` | Compile-time AST tests: granularity (`<= 250L`), logfmt-only, DIP layering, MIPS 64-bit atomic alignment, no prod mocks, justified `//nolint`. |

---

## 5. Lessons Learned & Resolved Architectural Pitfalls

1. **NDM CLI Fragility**: KeeneticOS 4.x/5.x changed CLI syntax (`ip policy dns-proxy`, URL escaping in `ip name-server`). Moving to HTTP RCI JSON POST (`/rci/`) eliminated CLI parsing breaks.
2. **Ghost Interface Race**: RCI returns `200 OK` before NDM creates `nwgX` in the kernel. `WaitInterface` subscribes to `RTM_NEWLINK` before inspecting the link state, removing TOCTOU races.
3. **PPE Mark Reset**: Hardware offloading (MediaTek PPE) can drop simple `-j MARK` tags on fast-path packets. `CONNMARK --restore-mark` / `--save-mark` with explicit `0xff` mask preserves routing state across the flowtable.
4. **External Proxy Bloat**: Early prototypes evaluated `sing-box`, `SmartDNS`, and Bubble Tea/GOTH WebUI stacks, which exceeded MIPS RAM/flash budgets. Consolidating into a pure-Go DNS Micro-Proxy, native ANSI CLI, and AmneziaWG 3.1+ reduced runtime memory to ~15 MB VmRSS.

## See Also
- [Ironclad PBR Orchestration](ironclad-pbr-orchestration.md)
- [ULM Manifesto](ulm-manifesto.md)
- [CLI & Configuration Reference](../reference/cli-and-config-spec.md)
- [Installation & Setup Guide](../how-to/installation-and-setup.md)
