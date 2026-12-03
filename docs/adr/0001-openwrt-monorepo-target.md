---
description: "ADR-0001: OpenWrt 23.05/24.10+ monorepo target (cmd/amnis-wrt) with native fw4/nftables Data Plane and AST compile-time isolation."
---

# ADR-0001: OpenWrt Monorepo Target (`cmd/amnis-wrt`)

- **Status:** Accepted
- **Date:** 2026-12-03
- **Milestone:** `v1.2-beta`

## Context

Amnis (`v1.1.0`) is a policy-based AmneziaWG 3.1+ Mode A & DNS micro-proxy daemon proven on Keenetic embedded routers (Entware `/opt`, `iptables` + Netlink `hash:net` IPSet, KeeneticOS HTTP RCI `127.0.0.1:79`).

In `v1.1.0`, filesystem layout paths (`internal/core/platform/paths.go`, including `OpenWrtPaths()`) and narrow platform contracts (`DNSInterceptor`, `HostDiscovery`, `ServiceLifecycle`, `RouterIdentity`) were extracted from shared core packages and guarded by `TestNoHardcodedOptPaths`.

We now want to support clean **OpenWrt 23.05 / 24.10+** (`fw4` / `nftables`, `procd`, `ubus` / DHCP leases, ≥ 128 MB RAM, ≥ 32–40 MB free flash) without forking the codebase or degrading Keenetic's binary footprint, MIPS stability, or zero-regression guarantees.

## Decision

### 1. Second Binary in the Same Monorepo (`cmd/amnis-wrt`)

- Keep `cmd/amnis` (Keenetic Entware) and `cmd/amnis-wrt` (OpenWrt) in the same Go module (`github.com/AmnisProject/amnis`).
- Share 100% of domain logic (`internal/core/*`), parser engine (`pkg/parsers/`), ULM 2.0 catalog (`lists/`), Control API (`internal/platform/api/`), and embedded Svelte 5 WebUI (`web/` -> `internal/platform/webui/`).
- Enforce strict compile-time isolation via an AST and package-graph meta-test (`internal/meta/platform_isolation_test.go`):
  - `cmd/amnis-wrt/...` and `internal/platform/openwrt/...` (including transitive dependencies) MUST NOT import `internal/platform/keenetic`, `internal/platform/rci`, or `internal/sysctx`.
  - `cmd/amnis/...` and `internal/platform/keenetic/...` MUST NOT import `internal/platform/openwrt`.

### 2. Native `fw4` / `nftables` Data Plane (`table inet amnis`)

- Reuse existing Linux Netlink `NetworkManager` (`LinkMonitor`) and `PBRManagerImpl` (`internal/platform/netstack/`) via a new constructor `netstack.NewManagerWith(l, ipset, fw)`.
- Implement `NFTSetManager` (`netstack.IPSetManager`) and `NFTFirewallManager` (`netstack.FirewallManager`) in `internal/platform/openwrt/` using atomic `nft -f -` transactions rather than adding a new Go netlink nftables dependency:
  - Keeps `go.mod` lean (6 direct dependencies).
  - Relies on `nft`'s native `flags interval; auto-merge;` for `ipv4_addr` sets (`amnis_unlock`, `amnis_unlock_2`..`16`) instead of reimplementing half-open CIDR interval merging in Go.
- Operate exclusively inside a dedicated `table inet amnis`, leaving `table inet fw4` untouched so `fw4 reload` never clobbers Amnis rules and `Cleanup()` is a single atomic `nft delete table inet amnis`:
  - `chain prerouting` (`priority mangle`): anchor bridge match (`br-lan`), `jump s2s` (Site-to-Site RFC1918 before LAN bypass), RFC1918/multicast return, 8-bit `ct mark` restore (`& 0xff`), `jump devices` (native `ether saddr` MAC sets — no `xt_mac` needed), `@amnis_unlock[_N]` mark `0x64..0x73`, 8-bit `ct mark` save.
  - `chain forward` (`priority -10`): `jump quic` (`udp dport 443 meta mark & 0xff != 0 reject with icmpx type port-unreachable`), `TCPMSS` clamping (`tcp option maxseg size set rt mtu`), VPN interface `accept`, and fallback `acct` chain (primary accounting uses `ConntrackAccountant` over `/proc/net/nf_conntrack`).
  - `chain postrouting` (`priority srcnat`): `oifname "<vpn>" masquerade`.

### 3. Anti-Blackhole DNS Interception

- Manage LAN `:53 -> :<listenPort>` redirection inside `table inet amnis` (`chain dns_dstnat { type nat hook prerouting priority dstnat - 10; policy accept; }`) with `iifname "<anchor>" udp/tcp dport 53 redirect to :<listenPort>`.
- On daemon stop / `SIGTERM`, `nft delete table inet amnis` removes the redirect in `<10 ms`, restoring direct client access to OpenWrt's stock `dnsmasq` without restarting `fw4` or leaving DNS blackholes.
- Local `.lan` or private zones continue to work via `SplitZoneRouter` (forwarding to `127.0.0.1:53`) while external resolution uses Amnis Built-in RFC 8484 Go DoH.

### 4. Host Discovery, `procd`, and Tunnel Provisioning

- `HostDiscovery`: query `ubus call luci-rpc getHostHints` when available, falling back automatically to `/tmp/dhcp.leases` + `/proc/net/arp` so minimal OpenWrt images without LuCI work out of the box.
- `ServiceLifecycle`: native OpenWrt `procd` script (`/etc/init.d/amnis`, `USE_PROCD=1`, respawn + `network`/`firewall` reload triggers).
- Tunneling: bundled `amneziawg-go` 3.1+ Mode A (`/usr/bin/amneziawg-go`) via `UserspaceProvisioner` by default, with optional detection of user-installed `kmod-amneziawg` interfaces.

### 5. Decoupling Shared Packages from RCI/Keenetic

- Extract Keenetic RCI-backed VPN provisioners (`NativeProvisioner`, `SystemProvisioner`, RCI mapper) out of `internal/core/vpn` into `internal/platform/keenetic/keeneticvpn`, making `internal/core/vpn` a pure-domain package.
- Replace direct `keenetic`/`rci` calls in `internal/platform/api` with a narrow optional `PlatformInspector` interface in `api.Deps`.
- Replace direct `rci.KeeneticClient` coupling in `internal/core/telemetry/vpn_provider.go` with a narrow `TunnelInspector` function/interface and add `nft` set element counting support alongside `ipset`.
- Teach `internal/core/diag` (`RunDoctor`, `WriteSanitizedArchive`) to inspect `nftables` (`table inet amnis`) when running on OpenWrt.

## Consequences

### Positive

- Zero duplication of DNS engine, ULM 2.0, Failover, Site-to-Site, Per-Device Tracker, Control API, or Svelte 5 WebUI.
- Compile-time proof (via AST + package dependency test) that Keenetic binaries never include OpenWrt code and OpenWrt binaries never include Keenetic RCI code.
- Zero-blackhole stop/restart and full `fw4 reload` resilience on OpenWrt 23.05 and 24.10+.
- Zero new Go module dependencies.

### Negative / Trade-offs

- Requires a one-time refactor of RCI provisioner imports in `cmd/amnis` and `internal/platform/api` (covered by full `task test` + `task lint` regression checks).
- Runtime relies on the `nft` binary present in OpenWrt `fw4` images (not legacy `fw3`/OpenWrt ≤ 21.02, which is explicitly out of scope).
- Interaction with `fw4` software/hardware flow offloading must be verified in the 2-node QEMU/KVM OpenWrt validation lab prior to `v1.2.0` GA.
