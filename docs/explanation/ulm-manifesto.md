# Universal List Manager (ULM) Manifesto

The **Universal List Manager (ULM)** (`internal/core/ulm/`) is the routing intelligence layer of Amnis. It ingests heterogeneous domain and CIDR unlock lists and serves zero-allocation lookups to the DNS Micro-Proxy while synchronizing L3 CIDR prefixes directly into the Linux kernel.

---

## 1. Embedded Design Constraints

Keenetic MT7621 routers (`KN-1011`) run Linux Kernel 4.9 with constrained RAM (128–512 MB) and slow flash storage:
- Standard `map[string]RouteID` hash maps with 100k+ entries bloat heap memory and cause GC pauses.
- Regex engines saturate MIPS CPU cores on every DNS packet.
- SQLite introduces unacceptable flash wear and query latency.

---

## 2. Hybrid L7 + L3 Architecture

### 2.1 L7 Reversed-Label Radix-Tree (`engine.go`)
Domains are stored right-to-left by DNS label (`com -> youtube -> www`) inside a Radix-Tree:
- **Lazy Child Allocation**: Leaf nodes keep `children == nil` until a subdomain is added, cutting pointer/map overhead by 5–10x on MIPS.
- **Zero-Allocation Matching**: `Match(domain)` scans backwards across `.` byte indices without `strings.Split`, achieving longest-suffix inheritance (e.g. `googlevideo.com` automatically covers `rr1.sn-xxx.googlevideo.com`) while letting deeper rules (including `ulm.RouteBypass`) override parent domains.

### 2.2 L3 CIDR Engine (`engine_l3.go`)
Services that connect by literal IPv4 address or CDN subnet ranges bypass DNS snooping. ULM therefore parses IPv4 CIDRs (e.g. `198.51.100.0/24`) and bare IPv4 addresses (normalized to `/32`) into a deduplicating `L3Engine`:
- **Direct IPSet Sync**: `Coordinator.SetIPSetSink(ipset, "amnis_unlock")` automatically pushes all VPN-routed L3 CIDRs (`routeID != RouteBypass`) into the `hash:net` kernel IPSet on both `Boot()` and every `RefreshAll()`.
- **Self-Healing Re-Sync**: If NDM flushes `amnis_unlock`, the 60-second maintenance loop recreates the `hash:net` set and re-injects `ulmCoord.CIDRs()`.

---

## 3. Ingestion Pipeline & Resilience

1. **AST Guard Transport (`internal/platform/network/`)**: All remote and local list reads pass through `AstGuard.FetchStream()`, which enforces HTTPS/HTTP policy, SSRF private-IP blocking, redirect validation (max 5 hops), 20 MB stream caps, and symlink-safe local path checks.
2. **Multi-Format Normalizer (`normalizer.go`)**: Streams line-by-line (64 KB initial / 1 MB max buffer), strips comments (`#`, `!`, `//`), skips AdBlock exception rules (`@@...`), strips URL schemes/ports/paths, converts IDN/Unicode labels to Punycode (`golang.org/x/net/idna`), and classifies each entry as `TypeDomain` or `TypeCIDR`.
3. **Single-Pass Shadow Cache (`persistence.go`)**: `SaveWithTee` streams bytes simultaneously to the normalizer and a temporary file (`.ulm-*.tmp`), syncing and atomically renaming to `/opt/var/amnis/cache/<sanitized-id>.bin` on commit. Uncommitted temp files are discarded on parse failure.
4. **Atomic Pointer Swap (`coordinator.go`)**: `RefreshAll` stages a brand-new Radix-Tree and `L3Engine` off the hot path. If an individual provider fails, its local shadow cache is loaded instead. If **all** providers fail, the previous active index is preserved untouched. Once built, `atomic.Pointer[Engine]` swaps instantaneously with zero dropped DNS queries.
5. **Shrinkage Sanity Guard**: If a previously populated provider shrinks by >50% to fewer than 10 entries, the provider is flagged `StatusSuspicious` in logs.

---

## 4. Custom Local Entries

Operators can add individual domains or IPv4 CIDRs via CLI:

```sh
amnis ulm add-domain example.org
amnis ulm add-domain 198.51.100.0/24
amnis ulm remove-domain example.org
amnis ulm sync
```

Entries are written atomically to `/opt/etc/amnis/custom_domains.list` and registered as the `custom-local` provider.

## See Also
- [ULM Input Formats](../reference/ulm-input-formats.md)
- [AST Guard & Secure Ingestion](../reference/ast-guard-and-ingestion.md)
- [Ironclad DNS Core Specification](../reference/ironclad-dns-core-spec.md)
