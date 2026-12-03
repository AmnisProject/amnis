---
description: "Empirical notes and architecture for direct Netlink IPSet management via github.com/vishvananda/netlink on Linux Kernel 4.9."
---

# IPSet Netlink Realization (Kernel 4.9 Protocol 6)

## 1. Executive Summary

Amnis manages its kernel IPSet (`amnis_unlock`, type `hash:net`, `maxelem 131072`) directly over `AF_NETLINK` (`NETLINK_NETFILTER` / `NFNL_SUBSYS_IPSET`) using **`github.com/vishvananda/netlink`** (`internal/platform/netstack/ipset.go`).

Direct Netlink eliminates `ipset` CLI fork/exec overhead during sub-millisecond DNS snooping and unifies route, rule, link, and IPSet operations onto a single Go dependency.

---

## 2. Historical Consolidation (Why `vishvananda/netlink` Won)

Early prototypes combined `mdlayher/netlink`, `ti-mo/netfilter`, and custom Netlink wire encoders alongside `vishvananda/netlink` for routes/rules. During the full architecture rebuild, Amnis consolidated **all** kernel Netlink operations (RTNETLINK links/routes/rules + `NFNL_SUBSYS_IPSET`) onto `github.com/vishvananda/netlink`:

- Dropped 6 transitive Netlink packages from `go.mod` and shrank the stripped MIPSle binary.
- Preserved native `hash:net` creation, `AddEntry`/`DelEntry`, `Flush`, and `IpsetList` entry counting without shelling out to `/usr/sbin/ipset`.
- Unified error handling (`EEXIST`, `ENOENT`, `EPERM`, `ENOBUFS`) in a single `internal/platform/netstack/` package.

---

## 3. Protocol Specification (Kernel 4.9 Constraints)

- **Netlink Family**: `AF_NETLINK` / `NETLINK_NETFILTER` (12)
- **Subsystem**: `NFNL_SUBSYS_IPSET` (3)
- **Protocol Version**: **IPSet Protocol 6** (mandatory on Linux Kernel 4.9-ndm)
- **Set Type & Revision**: `hash:net`, **Revision 1** (supports both single IPv4 `/32` entries from DNS snooping and arbitrary IPv4 CIDR subnets from `ULM L3Engine`)
- **Capacity**: `MaxElements: 131072` (`HashSize: 1024`)

### Key Netlink Operations

| Operation | Purpose | Idempotency Rule |
| :--- | :--- | :--- |
| `IpsetCreate` | Create `amnis_unlock` (`hash:net`, `Replace: false`) | Treat `EEXIST` as success. |
| `IpsetAdd` | Synchronous DNS `A` record (`/32`) & ULM CIDR injection | Treat `EEXIST` as success. |
| `IpsetDel` | Remove an IP/CIDR entry | Treat `ENOENT` as no-op. |
| `IpsetFlush` | Clear all set members on reload/teardown | Ignore `ENOENT` if set absent. |
| `IpsetList` | Count active entries for `amnis status` and telemetry | Supports Kernel 4.9 Revision 1 output. |

---

## 4. Field Research: Protocol 6 & Revision 1 Findings

1. **Protocol 7 Mismatch on KeeneticOS 4.x/5.x (Kernel 4.9-ndm)**:
   - Entware's `ipset` v7.21 binary defaults to Protocol 7 and logs `Kernel support protocol versions 6-6 while userspace supports protocol versions 6-7`; forcing Protocol 7 returns `EPROTONOSUPPORT`.
   - Native Netlink explicitly negotiates **Protocol 6**, eliminating warnings and protocol failures.
2. **Revision 1 Entry Counting on KN-1011**:
   - Kernel 4.9-ndm reports `hash:net` Revision 1 attributes during `IpsetList`; verified live on KN-1011 (MIPSle) and KN-1811 (ARM64).
3. **Pre-Creation Order Before `AMNIS_MANGLE`**:
   - Creating `amnis_unlock` before installing `-m set --match-set amnis_unlock dst` in `iptables` eliminates cold-start warnings (`715ms` zero-warning boot on KN-1011).

---

## 5. Security & Lifecycle

- Requires `CAP_NET_ADMIN` (standard for Entware root daemon on Keenetic).
- Synchronous DNS injection uses a bounded `200ms` context so kernel pressure can never stall DNS workers.
- `amnis uninstall` flushes and destroys `amnis_unlock` cleanly after removing `AMNIS_MANGLE` references.

---

## See Also

- [Ironclad PBR Orchestration](../explanation/ironclad-pbr-orchestration.md)
- [MIPS Compatibility Standard](../reference/mips-compatibility-standard.md)
