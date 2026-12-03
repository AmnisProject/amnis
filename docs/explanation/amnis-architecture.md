# Amnis Architecture

Amnis (Latin for *"stream"*) is a single-binary, policy-based VPN routing and DNS micro-proxy daemon built for embedded Linux routers — supporting both **Keenetic (Entware `/opt`, Kernel 4.9+)** via `cmd/amnis` and **OpenWrt `23.05` / `24.10` / `25.12+` (`fw4`/`nftables`, `procd`)** via `cmd/amnis-wrt` from one Clean Architecture monorepo (**88.1% shared Go code** and **100% shared Svelte 5 WebUI**).

It replaces fragile shell-script wrappers and bloated monolithic proxy suites with a deterministic Go engine that speaks **HTTP JSON RCI (`127.0.0.1:79`) + Netlink `ipset`/`iptables`** on Keenetic and **atomic `table inet amnis` (`nft -f -`) + `procd` + `ubus`** on OpenWrt, driving one unified 16-table Linux PBR engine (`vishvananda/netlink`).

---

## 1. Architectural Pillars

### 1.1 Strict AmneziaWG 3.1+ Mode A Mandate
Amnis **exclusively supports AmneziaWG 3.1+ Mode A** and strictly rejects legacy WireGuard as well as AmneziaWG `< 3.1` (`1.0`, `1.5`, `2.0`). See [TSPU & AmneziaWG 3.1+ Analysis](../research/tspu-and-awg31-analysis.md) for the DPI rationale.

Three transport provisioning paths are supported (all supporting optional non-destructive **Cascade Relay** via `EffectiveEndpoint()` and active-standby **HA Failover**):
- **Native RCI Path (KeeneticOS >= 5.2)**: `NativeProvisioner` (`internal/platform/keenetic/keeneticvpn/`) provisions an `Amnis_*` WireGuard/AWG interface via HTTP RCI `/rci/interface` with all 31 Mode A `.wireguard.asc` attributes (`Jc`, `Jmin`, `Jmax`, `S1`–`S4`, `H1`–`H4`, `I1`–`I5`, `HeaderProtectionKey`, `ContentPaddingAddition`, `RandomTrailers`, `DisableCookies`, and dynamic timers), leveraging KeeneticOS kernel integration and MediaTek PPE/WED hardware offload.
- **System Tunnel Path (KeeneticOS 5.2+ Router-Owned)**: `SystemProvisioner` (`internal/platform/keenetic/keeneticvpn/`) binds to an existing Keenetic-configured `WireguardX` (`nwgX`) interface, applying PBR/mangle rules and liveness probing without deleting or recreating the router-managed tunnel. Optional Cascade Relay is also supported via RCI `ExecuteRaw`, preserving `relay.orig_endpoint` for clean rollback when disabled.
- **Userspace UAPI Path (KeeneticOS < 5.2 & OpenWrt `23.05+`)**: `UserspaceProvisioner` (`internal/core/vpn/userspace_provisioner.go`) ensures `/dev/net/tun`, verifies the `header_protection_key` Mode A marker in `amneziawg-go` (`/opt/bin/amneziawg-go` on Keenetic, `/usr/bin/amneziawg-go` on OpenWrt) via a 32 KB streaming scan, spawns `amneziawg-go` on `awg0` with a dedicated lifecycle context and handshake freshness watchdog (`supervisor.SelfHealer`), applies configuration via UNIX socket UAPI (`/var/run/amneziawg/awg0.sock`) with strict `errno=0` verification, and configures link MTU, NAT masquerade, and PBR.

### 1.2 Built-In DNS Micro-Proxy (`127.0.0.1:9753`, UDP + TCP) & Built-In RFC 8484 DoH
`AmnisDNSBridge` (`internal/core/dns/`) operates as a zero-dependency UDP and TCP DNS snooping micro-proxy:
- **Platform DNS Interception**:
  - **Keenetic**: NDM Netfilter hook `/opt/etc/ndm/netfilter.d/100-amnis-dns` redirects UDP/TCP `:53` from the protected bridge (`br0` or Split Wi-Fi `br2`) to `127.0.0.1:9753` with a `! -s 127.0.0.0/8` loopback guard.
  - **OpenWrt**: `route_localnet=1` + `chain dns_dstnat` (`dnat ip to 127.0.0.1:9753`) inside isolated `table inet amnis` (plus `output` chain support for Site-to-Site Split-DNS). Stopping the daemon deletes `table inet amnis` in `<10 ms`, instantly restoring stock `dnsmasq` with zero DNS blackholes.
- **Synchronous Kernel Set Injection**: When a queried domain matches the active ULM Radix-Tree (with `routeID != ulm.RouteBypass`), resolved IPv4 `A` records are injected synchronously into the kernel `amnis_unlock[_N]` set (`ipset hash:net` on Keenetic / `nft` interval set on OpenWrt) with a 200 ms timeout **before** the DNS answer is sent to the client — eliminating first-packet WAN leaks.
- **IPv6 Leak Suppression**: When `network.disable_ipv6` is enabled, `AAAA` queries receive an immediate empty `NOERROR` reply (`NODATA`).
- **Built-in RFC 8484 Go DoH, Split-DNS Zones & Fail-Safe Upstream Chain**: Relays external queries through **Built-in RFC 8484 Go DoH** (enabled automatically with `force_doh` on OpenWrt and opt-in on Keenetic), `dns.local_upstream` (e.g. AdGuard Home), or local `127.0.0.1:53` (NDM DoH / `dnsmasq`) with strict DNS transaction ID verification, while routing configured internal zones (`amnis dns zone`) to local/Site-to-Site DNS peers. Direct plaintext fallback (`1.1.1.1:53`) is **disabled by default** (`dns.allow_plaintext_fallback: false`).

### 1.3 Universal List Manager (ULM): L7 Radix-Tree + L3 CIDR Sync
`internal/core/ulm/` ingests remote and local unlock lists through the SSRF-hardened **AST Guard** (`internal/platform/network/`):
- **L7 Domain Matching**: A reversed-label Radix-Tree with lazy child allocation (`nil` leaf maps) performs zero-allocation longest-suffix matching on 128 MB MIPS/OpenWrt routers.
- **L3 CIDR Direct Injection**: IPv4 CIDRs and bare IPv4 addresses are stored in `L3Engine` and batch-injected directly into `amnis_unlock[_N]` (`hash:net` / `nft` `flags interval; auto-merge;`) on both `Boot()` and every `RefreshAll()` cycle.
- **Shadow Cache & Atomic Swaps**: Provider lists are streamed via `io.TeeReader` to `<CacheDir>/<id>.bin` (`/opt/var/amnis/cache` on Keenetic, `/var/cache/amnis` on OpenWrt) and swapped atomically via `atomic.Pointer[Engine]`, preserving the active index if all remote sources fail.

### 1.4 Dual Data Plane (`iptables/ipset` & `fw4/nftables`), Per-Device Policies & Unified WebUI
- **Canonical Multi-Profile Kernel Parameters** (`internal/core/config/types.go`):
  - `fwmark` / `CONNMARK`: `0x64..0x73` (**8-bit mask `0xff`** — mapped deterministically to `route_id 1..16`, preserving the upper 24 bits for OpenWrt `mwan3` and `SQM`)
  - Routing Tables: `100..115` · `ip rule` Priorities: `90..105`
  - Kernel Sets: `amnis_unlock`, `amnis_unlock_2..16` (`ipset hash:net maxelem 131072` on Keenetic; `nft` `ipv4_addr` sets with `flags interval; auto-merge;` inside `table inet amnis` on OpenWrt)
  - DNS Bridge: `127.0.0.1:9753` (UDP + TCP) · Unified Optional WebUI: `br0:9780` / `br-lan:9780` (`OFF` by default)
- **Site-to-Site & RFC1918 Bypass**: Explicit Site-to-Site RFC1918 subnets (`amnis route add`) are evaluated **before** the general LAN bypass (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `224.0.0.0/4`), keeping local NAS/printers reachable while allowing remote corporate RFC1918 subnets over AWG.
- **Offload Coexistence**: On Keenetic, Direct WAN stays on MediaTek PPE/HWNAT; on OpenWrt, `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` accepts marked VPN flows before `fw4`'s `flow offload @ft` so `flow_offloading=1` accelerates Direct WAN without bypassing `awg0`.
- **Per-Device Policies & FastNAT-Safe VPN Accounting**: LAN clients are discovered via RCI `show ip hotspot` (Keenetic) or `ubus call luci-rpc getHostHints` with `/tmp/dhcp.leases` + `/proc/net/arp` fallback (OpenWrt). Per-MAC `Split` / `Full VPN` / `Direct Only` rules use `AMNIS_DEVICES` (`xt_mac` + IPSet fallback on Keenetic) or native `nftables` `ether saddr` sets (OpenWrt). Per-device VPN RX/TX traffic is sampled every 5 s by `ConntrackAccountant` (`internal/core/devices/conntrack_acct.go`) directly from `/proc/net/nf_conntrack` (`mark=100..115`), with firewall accounting fallback.
- **VPN-Scoped QUIC Blocking (`AMNIS_QUIC` / `chain quic`)**: When `network.block_quic` is enabled, `UDP/443` is rejected (`icmp-port-unreachable`, fallback `DROP`) strictly for VPN-marked flows (`0x64..0x73/0xff`), forcing HTTP/3 apps (such as SmartTube/AndroidTV) onto TCP/HTTP2 with PMTU clamping without affecting Direct WAN.
- **Unified Opt-In Control API & Embedded WebUI**: `internal/platform/api/` (stdlib `net/http`, `bcrypt` cost 10, CSRF, SSE DNS Inspector, async service restart/pause/resume, 1-click OTA update, SSRF-safe list preview) serves a single embedded `75.8 KB` gzip Svelte 5 SPA (`web/` -> `internal/platform/webui/`) strictly on the LAN bridge (`webui.enabled: false` by default). The UI queries `platform`, `supports_split_wifi`, and `default_bridge` from `/api/v1/system` to adapt seamlessly between Keenetic and OpenWrt.

---

## 2. System Topology

```mermaid
flowchart TB
    subgraph SCOPE["Protected Segment (Keenetic br0/br2 · OpenWrt br-lan)"]
        CLIENT["Client Device (Per-MAC Split | Full VPN | Direct)"]
    end

    subgraph DAEMON["Shared Amnis Daemon (cmd/amnis · cmd/amnis-wrt)"]
        BRIDGE["AmnisDNSBridge (:9753)\nBuilt-in DoH + Split-DNS + AAAA Guard + ULM Radix"]
        ULM["ULM 2.0 Coordinator\nL7 Radix + L3 CIDR Engine"]
        SUP["Supervisor, HA Failover & Reconciler\nIn-Place Recovery, awg0 Watchdog & Telemetry"]
    end

    subgraph KERNEL["Platform Data Plane & Shared 16-Table PBR"]
        KEEN["Keenetic: NDM Hook + Netlink ipset (hash:net)\n+ iptables AMNIS_MANGLE / AMNIS_DEVICES / AMNIS_QUIC"]
        OWRT["OpenWrt: Isolated table inet amnis (atomic nft -f -)\n+ dns_dstnat + fw4 flow_offloading Hook + ether saddr"]
        PBR["ip rule pref 90..105\nfwmark 0x64..0x73/0xff -> table 100..115"]
    end

    subgraph EGRESS["Egress Planes"]
        LAN["Main LAN (RFC1918 Bypass)"]
        AWG["AmneziaWG 3.1+ Mode A\n(nwgX Keenetic 5.2+ / awg0 Userspace + Relay / S2S)"]
        WAN["ISP Direct WAN\n(Keenetic PPE/HWNAT · OpenWrt fw4 flow_offloading)"]
    end

    CLIENT -->|"DNS :53"| BRIDGE
    BRIDGE -->|"Sync A-record inject (<=200ms)"| KEEN
    BRIDGE -->|"Sync A-record inject (<=200ms)"| OWRT
    ULM -->|"Boot & 6h L3 CIDR batch"| KEEN
    ULM -->|"Boot & 6h L3 CIDR batch"| OWRT
    SUP -.->|"Reconcile"| KEEN
    SUP -.->|"Reconcile"| OWRT
    CLIENT -->|"Outbound Packet"| KEEN
    CLIENT -->|"Outbound Packet"| OWRT
    KEEN -->|"RFC1918"| LAN
    OWRT -->|"RFC1918"| LAN
    KEEN -->|"fwmark 0x64..0x73"| PBR
    OWRT -->|"fwmark 0x64..0x73"| PBR
    PBR --> AWG
    KEEN -->|"Unmarked"| WAN
    OWRT -->|"Unmarked"| WAN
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
| **CLI Targets** | `cmd/amnis/`, `cmd/amnis-wrt/` | Thin platform-specific entrypoints (~1,050 LOC on OpenWrt): wire Keenetic (`RCI`/`iptables`/`S96amnis`) or OpenWrt (`fw4`/`nftables`/`procd`/`ubus`) adapters into the shared CLI & daemon engine. |
| **Shared CLI** | `internal/cli/` | Vendor-neutral CLI command engine (`devices`, `dns`, `doctor`, `failover`, `logs`, `probe`, `route`, `service`, `status`, `ulm`, `uninstall`, `update`, `vpn`, `webui`) shared 100% by Keenetic & OpenWrt. |
| **Testbench** | `cmd/amnis-testbench/` | SSH-driven hardware validation runner with SOPS decryption and SHA-256 verification. |
| **Core Domain** | `internal/core/config/`, `internal/core/platform/` | Canonical constants, schema validation, deep `Clone()`, atomic JSON persistence, `PlatformPaths` (`KeeneticEntwarePaths()`, `OpenWrtPaths()`), and narrow platform contracts (`DNSInterceptor`, `HostDiscovery`, `ServiceLifecycle`, `RouterIdentity`). |
| **Core Domain** | `internal/core/setup/` | Unified setup & provisioning engine shared by CLI Dual Wizard, JSON presets, and WebUI. |
| **Core Domain** | `internal/core/devices/` | Platform-agnostic LAN tracker (`HostDiscovery`), per-MAC policy state, and FastNAT-safe `/proc/net/nf_conntrack` `ConntrackAccountant` (`AMNIS_ACCT` / `nft` fallback). |
| **Core Domain** | `internal/core/dns/` | Pure UDP+TCP DNS micro-proxy with Built-in RFC 8484 Go DoH, Split-DNS zones, `IP -> MAC` device policy lookup, `MatchWithSource`, and latency/upstream telemetry (zero `rci`/`netstack` imports). |
| **Core Domain** | `internal/core/ulm/` | ULM 2.0 catalog (`lists/catalog.yaml`), Lazy Radix-Tree (`RouteBypass` precedence), multi-format normalizer (`v2fly`/`dnsmasq`/Clash/GitHub `blob->raw`), L3 CIDR engine, SHA-256 OTA feed, shadow cache. |
| **Core Domain** | `internal/core/vpn/`, `internal/core/failover/` | Pure-domain `UserspaceProvisioner` (`amneziawg-go` UAPI), Cascade Relay (`orig_endpoint` rollback), active-standby HA Failover coordinator, and encrypted-permission `Store`. |
| **Core Domain** | `internal/core/supervisor/` | Critical payload lifecycle with rollback, health prober, `awg0` handshake freshness watchdog, and `PBRRecoverer`. |
| **Core Domain** | `internal/core/telemetry/` | Lock-free `Hub`, ring-buffer history, `/proc` system provider, IPSet/`nft`/VPN/device providers (MIPS32-aligned structs). |
| **Platform** | `internal/platform/api/`, `internal/platform/webui/` | Opt-in LAN-only Control API (`:9780`), `bcrypt` auth, CSRF, SSE DNS Inspector, async controls, OTA updates, and `//go:embed` bridge serving the unified `75.8 KB` gzip Svelte 5 SPA (`web/`). |
| **Platform** | `internal/platform/atomicfs/` | Crash-safe `CreateTemp -> Chmod -> Write -> Sync -> Close -> Rename -> DirSync`. |
| **Platform (Keenetic)** | `internal/platform/keenetic/`, `internal/platform/keenetic/keeneticvpn/`, `internal/platform/rci/` | KeeneticOS audit, HTTP RCI client, RCI `NativeProvisioner`/`SystemProvisioner`, NDM hook generator, RCI DNS snapshot/restore, Split Wi-Fi (`br2`), KVAS purge. |
| **Platform (OpenWrt)** | `internal/platform/openwrt/` | Atomic `nft -f -` `NFTSetManager` + `NFTFirewallManager` (`table inet amnis`), `fw4` flow-offloading include, `route_localnet` DNS interceptor, `procd` service lifecycle, `ubus`/DHCP/ARP host discovery. |
| **Platform (Shared)** | `internal/platform/netstack/`, `internal/platform/network/`, `internal/platform/logger/`, `internal/platform/termui/`, `internal/platform/updater/` | Netlink `LinkMonitor` + `PBRManager` (plus Keenetic `iptables`/`ipset`), SSRF-hardened AST Guard, Logfmt `RotatingWriter`, shared ANSI TUI primitives, and configurable SHA-256 OTA updater. |
| **Parsers** | `pkg/parsers/` | Strict AmneziaWG 3.1+ Mode A INI & `vpn://` (Qt zlib) parser with fuzz-tested validation. |
| **Meta Guards** | `internal/meta/` | Compile-time AST tests: granularity (`<= 250L`), logfmt-only, DIP layering, `TestPlatformIsolation` (Keenetic ↔ OpenWrt compile-time boundary), `TestNoHardcodedOptPaths`, MIPS 64-bit atomic alignment, no prod mocks, justified `//nolint`. |

---

## 5. Lessons Learned & Resolved Architectural Pitfalls

1. **NDM CLI Fragility (Keenetic)**: KeeneticOS 4.x/5.x changed CLI syntax (`ip policy dns-proxy`, URL escaping in `ip name-server`). Moving to HTTP RCI JSON POST (`/rci/`) eliminated CLI parsing breaks.
2. **Ghost Interface Race (Keenetic)**: RCI returns `200 OK` before NDM creates `nwgX` in the kernel. `WaitInterface` subscribes to `RTM_NEWLINK` before inspecting the link state, removing TOCTOU races.
3. **PPE & `fw4` Flow Offload Coexistence**: Hardware/software offloading (MediaTek PPE on Keenetic, `flow_offloading=1` on OpenWrt `fw4`) can bypass or reset simple marks on fast-path packets. Using 8-bit `CONNMARK` (`0xff`) on both platforms plus `/usr/share/nftables.d/chain-pre/forward/100-amnis-vpn.nft` on OpenWrt preserves Direct WAN acceleration while keeping VPN traffic strictly inside the tunnel.
4. **OpenWrt `nftables` Isolation & Anti-Blackhole DNS**: Mutating `table inet fw4` directly breaks on every `fw4 reload` and risks leaving clients without DNS when the daemon stops. Operating inside an isolated `table inet amnis` applied via atomic `nft -f -` makes `fw4 reload` harmless and allows `<10 ms` zero-blackhole teardown (`nft delete table inet amnis`).
5. **External Proxy Bloat**: Early prototypes evaluated `sing-box`, `SmartDNS`, and Bubble Tea/GOTH WebUI stacks, which exceeded 128 MB router RAM/flash budgets. Consolidating into a pure-Go DNS Micro-Proxy, shared native ANSI CLI, and AmneziaWG 3.1+ reduced runtime memory to `~12–19 MB VmRSS`.

## See Also
- [ADR-0001: OpenWrt Monorepo Target](../adr/0001-openwrt-monorepo-target.md)
- [Ironclad PBR Orchestration](ironclad-pbr-orchestration.md)
- [ULM Manifesto](ulm-manifesto.md)
- [CLI & Configuration Reference](../reference/cli-and-config-spec.md)
- [Keenetic Setup Guide](../how-to/installation-and-setup.md) · [OpenWrt Setup Guide](../how-to/openwrt-setup.md)
