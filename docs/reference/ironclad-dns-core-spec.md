---
description: "Technical specification for the Amnis DNS Micro-Proxy (127.0.0.1:9753 UDP+TCP), synchronous Netlink IPSet injection, and safe upstream failover."
---

# Technical Specification: Amnis Ironclad DNS Core

## 1. Overview

The **Amnis DNS Core** (`internal/core/dns/`) is a pure-domain, zero-dependency Go DNS micro-proxy listening on **`127.0.0.1:9753`** over both **UDP and TCP**. It intercepts client DNS queries redirected from the managed bridge (`br0` or Split Wi-Fi `br2`) via the NDM `AMNIS_DNAT` netfilter chain, matches domains against the Unlock List Manager (`ULM`) Radix Tree, injects matched IPv4 answers synchronously into the kernel `amnis_unlock` (`hash:net`) IPSet via Netlink, and forwards traffic cleanly to Keenetic NDM DoH (`127.0.0.1:53`) or a user-configured local resolver (such as AdGuard Home).

Architectural boundary: `internal/core/dns` has **zero imports** of `internal/platform/rci` or `internal/platform/netstack`. All kernel and RCI orchestration lives in `internal/platform/keenetic/` and `internal/platform/netstack/` behind narrow interfaces (`IPSetAdder`), enforced by `internal/meta/architecture_test.go`.

---

## 2. Design Lessons & Resolved Pitfalls

*   **Attempt #1: CLI-First Orchestration (`ndmc`)** — High per-call latency (200ms+) and breaking CLI changes across KeeneticOS 4.x/5.x made `ndmc` unsuitable for real-time control. Replaced by direct HTTP RCI (`127.0.0.1:79`).
*   **Attempt #2: Direct `:53` Binding & `opkg dns-override`** — Relying on `_NDM_HOTSPOT_DNSREDIR` proved brittle across firmware revisions when NDM reloaded its firewall. Replaced by the NDM netfilter hook `/opt/etc/ndm/netfilter.d/100-amnis-dns` redirecting bridge `:53` UDP/TCP traffic to `127.0.0.1:9753`.
*   **Attempt #3: Heavy DNS Libraries (`miekg/dns`)** — High per-request heap allocations triggered GC pauses on 128 MB MT7621 routers. Replaced by `golang.org/x/net/dns/dnsmessage` with `sync.Pool` buffer reuse.
*   **Attempt #4: Asynchronous IPSet Injection Race** — Returning the DNS reply before inserting the resolved IP into `ipset` caused the client's very first TCP SYN to miss `AMNIS_MANGLE` and leak directly over WAN. Fixed by **synchronous `AddBatch`** with a strict `200ms` timeout before replying to the client.
*   **Attempt #5: Plain `iptables -j MARK` vs PPE Flowtable** — Hardware PPE/HWNAT resets packet marks on established flows. Resolved via `CONNMARK --set-xmark 0x64/0xff` and `--restore-mark --nfmask 0xff --ctmask 0xff`.

---

## 3. Interception Layer (`AMNIS_DNAT`)

DNS redirection is owned by `internal/platform/keenetic/hook.go` and persisted at `/opt/etc/ndm/netfilter.d/100-amnis-dns` so rules survive WAN reconnects, Wi-Fi toggles, and NDM firewall reloads:

- Intercepts **both UDP and TCP port 53** arriving on the managed bridge (`-i <bridge>`) while excluding router loopback (`! -s 127.0.0.0/8`).
- Redirects matched packets to `127.0.0.1:<listen_port>` (default `9753`), including anti-bypass interception of hardcoded client resolvers (e.g. `8.8.8.8:53`, `1.1.1.1:53`).
- `amnis pause` / `amnis resume` toggles the interception jump without tearing down the daemon or tunnel.

---

## 4. Micro-Proxy Pipeline (`internal/core/dns/`)

### 4.1. Transports & Resource Bounds

- **UDP Listener (`127.0.0.1:9753`)**: Pooled buffers (`sync.Pool`) and `golang.org/x/net/dns/dnsmessage` parsing for minimal heap pressure on MIPSle (`< 1 MB` Go heap).
- **TCP Listener (`127.0.0.1:9753`)**: Handles truncated (`TC=1`) retries and large responses (DNSSEC / multi-record answers) with strict RFC 1035 2-byte length framing, bounded concurrent connections, and per-connection read/write deadlines.
- **Idempotent Lifecycle**: `Start(ctx)` and `Stop()` are synchronized and safe to invoke across supervisor restarts and graceful shutdowns.

### 4.2. Request Processing Workflow

1. **Ingress Parse**: Parse `Header` and `Question` using `dnsmessage.Parser`.
2. **Per-Device Policy Check (`IP -> MAC`)**: Resolve client source IP against the RCI hotspot `IP -> MAC` cache (`devices.Tracker`):
   - `Direct Only` devices skip VPN snooping (`amnis_unlock` injection is bypassed for their queries).
   - `Full VPN (route_id N)` devices route all non-RFC1918 traffic via `AMNIS_DEVICES` (`mark=0x64+N-1`).
3. **IPv6 Anti-Leak (`AAAA` Suppression)**: When `network.disable_ipv6` is `true` and `Question.Type == TypeAAAA`, return an immediate synthetic `NOERROR` (`NODATA`, `ANCOUNT=0`) response so dual-stack clients fall back cleanly to IPv4 without leaking outside PBR Tables `100..115`, incrementing `blocked_aaaa` telemetry.
4. **ULM Route Classification (`MatchWithSource`)**: Query the L7 Radix Tree (`ulm.Router`), returning both the target `route_id` and the matched provider `list_name` (surfaced in SSE Live DNS Inspector and `amnis probe --trace`):
   - `RouteBlackhole`: Return immediate synthetic `NXDOMAIN` (or `0.0.0.0`) without upstream forwarding.
   - `RouteBypass` (`route_id=0`): Forward normally and explicitly skip IPSet injection even if a broader parent domain is listed.
   - `RouteVPN` (`route_id 1..16`): Mark the query as eligible for egress IPSet snooping into the matching profile set (`amnis_unlock`, `amnis_unlock_2..16`).
5. **Upstream Forwarding & Transaction Safety**:
   - Validate upstream response `Header.ID == request.Header.ID` to prevent late-packet transaction cross-talk.
   - Reset/discard pooled upstream sockets upon timeout or read error so stale replies cannot poison subsequent queries.
   - Track per-upstream query counters, error rates, and rolling `avg_latency_ms` in DNS telemetry.
6. **Egress Snooping & Synchronous Netlink Injection**:
   - When `RouteVPN` matched, extract all IPv4 `A` records from the `Answer` section.
   - Call `ipset.AddBatch(ctx, ips)` synchronously with a **200ms bounded context** into the target `amnis_unlock[_N]` (`hash:net`, via `github.com/vishvananda/netlink`) **before** writing the DNS response back to the client.
   - Emit structured query telemetry to `/opt/var/log/amnis-queries.log` (`component=dns-query`) and broadcast live events to subscribed WebUI SSE clients.

---

## 5. Safe Upstream Failover Chain

Amnis never silently leaks plaintext DNS to public resolvers by default:

1. **Primary Upstream**:
   - If `dns.local_upstream` is configured (e.g. local AdGuard Home `127.0.0.1:5353`), forward there first.
   - Otherwise forward to Keenetic NDM's DoH-backed resolver (`127.0.0.1:53`).
2. **Secondary Failover (Custom Local Upstream Down)**:
   - If `dns.local_upstream` times out or fails, automatically fail over to **`127.0.0.1:53`** (router-local encrypted DoH via NDM).
3. **Emergency Plaintext Fallback (Opt-In Only)**:
   - Direct UDP `1.1.1.1:53` is **disabled by default** (`dns.allow_plaintext_fallback: false`).
   - Only if the operator explicitly sets `dns.allow_plaintext_fallback: true` in `amnis.json` will Amnis fall back to `1.1.1.1:53` when all local encrypted upstreams fail.

---

## 6. Router DNS & IPv6 Hardening (`internal/platform/keenetic/`)

During `amnis setup` / `amnis start`, the platform layer applies reversible router hardening via RCI (`127.0.0.1:79`):

- **ISP DNS Stripping**: Removes ISP-pushed DNS servers on WAN interfaces (`interface <WAN> ip no name-servers` on KeeneticOS 5+, `no ip name-servers` on 4.x).
- **DoH Provisioning**: Registers configured `dns.upstreams` (Cloudflare, Google, Quad9) in NDM when `dns.force_doh` is enabled, persisting pre-install DNS state into `network.bridge_dns_snapshot`.
- **IPv6 Lockdown**: Disables IPv6 on the managed bridge and enforces `net.ipv6.conf.all.disable_ipv6=1` when `network.disable_ipv6` is enabled.
- **Zero-Drift Rollback**: `amnis uninstall --full` restores `bridge_dns_snapshot`, removes `100-amnis-dns`, and flushes all `AMNIS_*` netfilter/IPSet/PBR artifacts.

---

## See Also

- [Amnis Architecture](../explanation/amnis-architecture.md)
- [Ironclad PBR Orchestration](../explanation/ironclad-pbr-orchestration.md)
- [ULM Manifesto](../explanation/ulm-manifesto.md)
- [CLI & Configuration Reference](cli-and-config-spec.md)
