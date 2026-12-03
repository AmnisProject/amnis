---
description: "AST Guard security boundary, SSRF/redirect/symlink protection, tiered memory limits, and ULM/VPN ingestion flow."
---

# Amnis Secure Transport (AST) & Universal Ingestion

## 1. Threat Model on Embedded Routers

Allowing a router daemon with `CAP_NET_ADMIN` to fetch external VPN profiles and unlock lists introduces four primary attack vectors:

- **SSRF (Server-Side Request Forgery)**: Crafted URLs or HTTP 3xx redirects targeting `127.0.0.1:79` (unauthenticated Keenetic RCI), `192.168.1.1`, or link-local endpoints.
- **Path Traversal & Symlink Escape**: Local file paths escaping allowed directories via `..` or malicious symlinks.
- **OOM Exhaustion**: Loading an unbounded remote blocklist into RAM on a 128 MB MT7621 router.
- **Flash Corruption**: Partial writes during sudden router power loss.

---

## 2. Unified Security Gateway (`internal/platform/network/ast_guard.go`)

`AstGuard` is the single security boundary for all external and local data ingestion:

- **Protocol Hardening**: Only `https://` is accepted for remote URLs; plaintext `http://` is rejected.
- **Transport-Level SSRF Shield**: Custom `DialContext` resolves DNS first and rejects loopback, RFC1918 private, link-local, unspecified, and multicast IPs on both the initial request **and every HTTP redirect hop**.
- **Redirect Caps**: Enforces a strict redirect limit and re-validates scheme/host/IP on each hop.
- **Safe Local & Inline Ingestion**:
  - Inline payloads (`vpn://...` or `[Interface]` INI blocks) are detected in memory (`isInlineConfigPayload`) and never touched as filesystem paths.
  - Local files undergo `filepath.Clean` + symlink resolution (`filepath.EvalSymlinks`) against allowed roots before opening.
- **Tiered Size Caps**:
  - `FetchConfig` (`<= 1 MB`): Bounded `io.LimitReader` for VPN profiles and JSON presets.
  - `FetchStream` (`<= 20 MB`): Streaming `io.ReadCloser` for ULM domain/CIDR lists, keeping heap usage flat regardless of list length.

---

## 3. Data Flow

```mermaid
flowchart TD
    Source["URL / Local File / Inline vpn://"] --> AST["AstGuard (internal/platform/network)"]
    AST --> Check{"Scheme, SSRF, Symlink & Size"}
    Check -->|"Rejected"| Err["Return Error + Log"]
    Check -->|"Config <= 1 MB"| Mem["FetchConfig (RAM)"]
    Check -->|"List <= 20 MB"| Stream["FetchStream (Streaming)"]
    Mem --> Parsers["pkg/parsers (Strict AWG 3.1+ Mode A)"]
    Parsers --> Store["vpn.Store (atomicfs, 0600)"]
    Stream --> Coord["ULM Coordinator (Staging + Tee)"]
    Coord --> L7["L7 Radix Tree (Domains / Bypass / Blackhole)"]
    Coord --> L3["L3 Engine (CIDR -> Netlink amnis_unlock)"]
```

---

## 4. Atomic Persistence & Cleanup

Every persisted artifact (configs, VPN profiles, ULM cached lists) uses atomic staging:
- **Config & Profiles**: `internal/platform/atomicfs.WriteAtomic` (`.tmp` -> `fsync` -> `os.Rename` -> dir `fsync`).
- **ULM Cache**: `SaveWithTee` streams into a `.tmp` file during parsing; if parsing fails or context cancels, `Discard()` deletes the `.tmp` file so the previous known-good cache remains untouched.

---

## 5. Verification

- Unit & negative-path SSRF/redirect/symlink tests in `internal/platform/network/ast_guard_test.go`.
- Native Go fuzzing on `pkg/parsers` (`FuzzParseAmneziaWG`, `FuzzParseVPNURI`) and `AstGuard`.

---

## See Also

- [ULM Manifesto](../explanation/ulm-manifesto.md)
- [ULM Input Formats](ulm-input-formats.md)
- [Engineering Standards](engineering-standards.md)
