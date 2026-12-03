---
description: "Specification of all domain, CIDR, AdBlock, and hosts formats supported by the Unlock List Manager (ULM)."
---

# ULM Input Formats Reference

This document specifies all input formats supported by the **Unlock List Manager (ULM)** (`internal/core/ulm/`).

---

## 1. Supported Entry Types

ULM classifies every normalized line automatically during streaming ingestion:

### 1.1. Domains (L7 Radix Tree)
- **Syntax**: `example.com`, `sub.example.com`, `*.example.com`
- **Behavior**: Reversed-label Longest Prefix Match (`example.com` covers `www.example.com`, `api.example.com`, etc.). Wildcard prefixes (`*.`) are stripped during normalization.
- **Routing**: Matched during DNS snooping on `127.0.0.1:9753` -> resolved IPv4 `A` records are synchronously injected into `amnis_unlock`.

### 1.2. IPv4 Addresses & CIDR Subnets (L3 Engine -> Kernel IPSet)
- **Syntax**: `91.108.4.0/22`, `198.51.100.10/32`, or bare IPv4 `198.51.100.10` (automatically normalized to `/32`).
- **Behavior**: Validated via `netip.ParsePrefix` / `netip.ParseAddr`, deduplicated in `L3Engine` (`internal/core/ulm/engine_l3.go`), and pushed directly into the kernel **`amnis_unlock`** (`hash:net`) IPSet via Netlink on `Boot()` and `RefreshAll()`.
- **Routing**: Traffic destined for these prefixes is routed via VPN Table `100` immediately at L3, even without a prior DNS query.

### 1.3. AdBlock Rules (`RouteBlackhole`)
- **Syntax**: `||tracker.example.com^`
- **Behavior**: Strips `||` and `^`, binds the domain to `RouteBlackhole`. The DNS Micro-Proxy returns `NXDOMAIN` without forwarding upstream.

### 1.4. Bypass Rules (`RouteBypass`)
- **Syntax**: `@@||local.example.com^` or explicit bypass list entries
- **Behavior**: Maps the domain to `RouteBypass`. The DNS Micro-Proxy forwards normally and skips IPSet injection even if a broader parent domain is routed via VPN.

### 1.5. Hosts Format
- **Syntax**: `0.0.0.0 ads.example.com` or `127.0.0.1 tracker.example.com`
- **Behavior**: Extracts the domain column and classifies it accordingly.

### 1.6. Community & Proxy Rule Formats (`normalizer_formats.go`)
ULM 2.0 ingests popular router and proxy list formats directly without pre-conversion:
- **`dnsmasq` / `nftset` rules**: `address=/example.com/...`, `ipset=/example.com/...`, `server=/example.com/...`, `nftset=/example.com/...` — extracts the domain between the first two `/`.
- **Clash / Surge rules** (plain or YAML `- ` list items): `DOMAIN,example.com`, `DOMAIN-SUFFIX,example.com`, `IP-CIDR,198.51.100.0/24,no-resolve`.
- **`v2fly` / `geosite` rules**: `domain:example.com`, `full:api.example.com`, `geosite:example.com`, `ip-cidr:198.51.100.0/24`.
- **JSON-lines / JSON objects**: Extracts string values from `"hostname"`, `"domain"`, or `"ip"` keys.
- **GitHub UI URL normalization**: `NormalizeListURL` automatically converts pasted `https://github.com/<org>/<repo>/blob/<ref>/<path>` links into `https://raw.githubusercontent.com/...` URLs before fetching.

---

## 2. Normalization Pipeline

| Step | Action | Example |
| :--- | :--- | :--- |
| **1. Trim** | Strip leading/trailing whitespace and CR/LF. | `" Example.COM "` -> `"Example.COM"` |
| **2. Comment Strip** | Strip text after `#`, `;`, or `//`. | `example.com # note` -> `example.com` |
| **3. Lowercase** | Convert ASCII characters to lowercase. | `Example.COM` -> `example.com` |
| **4. Scheme/Path Strip** | Remove `http://`, `https://`, and trailing `/path`. | `https://api.example.com/v1` -> `api.example.com` |
| **5. Wildcard Strip** | Remove leading `*.`. | `*.example.com` -> `example.com` |
| **6. Classification** | Detect CIDR/bare IPv4 (L3) vs domain/AdBlock/bypass (L7). | `198.51.100.5` -> `198.51.100.5/32` |
| **7. Validation** | Reject empty tokens, invalid CIDRs, or domains > 253 chars / missing `.`. | `invalid` -> skipped |

---

## 3. Ingestion Sources & CLI Management

### 3.1. Local Custom List (`/opt/etc/amnis/custom_domains.list`)
Plain text, one domain or CIDR per line. Managed directly or via CLI:

```sh
amnis ulm add-domain example.com
amnis ulm add-domain 198.51.100.0/24
amnis ulm remove-domain example.com
amnis ulm list
```

### 3.2. Custom & Remote Providers (`amnis.json` -> `ulm.providers`)
Remote providers are fetched exclusively through `AstGuard.FetchStream` (HTTPS-only, SSRF-protected, `<= 20 MB` streaming limit) and staged atomically in `/opt/var/amnis/cache/`. Both CLI and WebUI support custom local lists (`user-*` under `/opt/etc/amnis/lists/`), external URL lists (`ext-*`), optional category `tags`, and bypass lists (`--bypass` / `route_id: 0`):

```sh
amnis ulm add-list --id itdog --url https://raw.githubusercontent.com/.../inside-raw.lst
amnis ulm add-list --id ru-extra --url https://github.com/org/repo/blob/main/bypass.lst --bypass
amnis ulm remove-list itdog
amnis ulm sync
```

In WebUI, custom/external lists also support SSRF-safe live preview (`POST /api/v1/ulm/preview`) showing parsed domain/CIDR counts before saving. If a remote download or parse fails, `SaveWithTee` calls `Discard()` to remove the partial `.tmp` file and retains the previous verified cache.

---

## 4. Precedence & Conflict Resolution

1. **Longest Suffix Specificity (L7)**: `mail.example.com` (`RouteBypass`) overrides parent `example.com` (`RouteVPN`).
2. **AdBlock Override**: `||telemetry.example.com^` (`RouteBlackhole`) overrides `example.com` (`RouteVPN`).
3. **L3 CIDR Direct Match**: Prefixes loaded into `amnis_unlock` match at L3 in `AMNIS_MANGLE` regardless of DNS query history.

---

## See Also

- [ULM Manifesto](../explanation/ulm-manifesto.md)
- [AST Guard & Universal Ingestion](ast-guard-and-ingestion.md)
- [CLI & Configuration Reference](cli-and-config-spec.md)
