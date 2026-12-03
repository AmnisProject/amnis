---
description: "Engineering invariants for Amnis: Clean Architecture boundaries, granularity, MIPS safety, atomic persistence, hermetic testing, and security gates."
---

# Amnis Engineering Standards

## 1. Architectural Invariants

1. **Clean Architecture & Dependency Inversion (DIP)**:
   - `internal/core/*` contains pure domain logic and defines narrow interfaces for infrastructure dependencies.
   - `internal/core/*` MUST NOT import `internal/platform/rci`, `internal/platform/netstack`, or `internal/platform/tui`.
   - Enforced automatically by `TestArchitectureDIP` in `internal/meta/architecture_test.go`.
2. **Strict AmneziaWG 3.1+ Mode A Mandate**:
   - Legacy WireGuard and AmneziaWG `< 3.1` (`1.0`, `1.5`, `2.0`) are rejected across parsers, CLI, and provisioners.
   - No TCP proxy engines (`Xray`, `VLESS`, `sing-box`, `Shadowsocks`) or `SmartDNS` wrappers are permitted.
3. **File Granularity (200/250-Line Rule)**:
   - Target `< 200` lines per `.go` source file; hard ceiling `250` lines.
   - Split modules along clear responsibilities (transport vs domain logic vs lifecycle/orchestration).
4. **Zero Unjustified Suppressors (`//nolint`)**:
   - Fix root causes instead of silencing linters. Any `//nolint:<linter>` directive MUST include an inline `//` architectural justification, enforced by `TestNolintJustification`.

---

## 2. Defensive Networking & Embedded Safety

- **Flexible RCI Parsing**: Always decode KeeneticOS JSON responses via `internal/platform/rci/flex` to tolerate 4.x/5.x schema variations without panicking.
- **Context Propagation Everywhere**: Every network call, subprocess execution, and blocking wait MUST accept and respect `context.Context`.
- **Wrapped Errors**: Always preserve error chains via `fmt.Errorf("context: %w", err)` and never silently discard errors on close/write paths.
- **RTNETLINK Synchronization**: Use `netstack.WaitInterface` (subscribing before checking link presence to eliminate TOCTOU races) rather than blind `time.Sleep` waits.
- **Interface Name Normalization**: Translate Keenetic NDM names (`Bridge0`, `Wireguard0`) to Linux kernel names (`br0`, `nwg0`) at the platform boundary before invoking Netlink or `iptables`.
- **MIPS Compatibility**: Adhere strictly to [MIPS Compatibility Standard](mips-compatibility-standard.md) (`GOMIPS=softfloat`, 64-bit atomics first in struct, Kernel 4.9 `iptables -w` + `vishvananda/netlink` `hash:net` Protocol 6).

---

## 3. Atomic Persistence Standard (`internal/platform/atomicfs`)

Direct non-atomic writes to configuration or state files on router flash storage are prohibited. All critical writes MUST go through `internal/platform/atomicfs`:

1. Write full payload to a sibling `.tmp` file with explicit mode (`0600` for secrets/profiles, `0644` for non-secret state).
2. `fsync()` the temporary file descriptor and verify `Close()`.
3. Atomically `os.Rename()` over the target path.
4. `fsync()` the parent directory so metadata survives sudden power loss.
5. Maintain a `.bak` fallback copy for automatic recovery on corrupt JSON (`config.Manager`) or failed OTA self-update (`cmd_update.go`).

---

## 4. Security & Zero-Plaintext-Secrets Gates

- **AST Guard (`internal/platform/network/`)**: All external HTTP/file ingestion goes through `AstGuard` (HTTPS-only remote fetches, SSRF/private-IP blocking on dial & redirects, symlink traversal check, strict byte limits: `1 MB` config / `20 MB` stream). See [AST Guard & Ingestion](ast-guard-and-ingestion.md).
- **Fail-Closed Supply Chain Verification**: `scripts/install.sh`, `amnis update`, and `cmd/amnis-testbench` MUST verify SHA-256 checksums before extracting or replacing binaries.
- **SOPS + age Secrets**: Real router IPs, SSH credentials, and VPN keys live exclusively in SOPS-encrypted `secrets/*.sops.*`. Unit tests use RFC 5737 addresses (`198.51.100.x`, `203.0.113.x`) and synthetic `dGVzdC1...` test keys.

---

## 5. Logging & Observability

- Logfmt only (`slog.NewTextHandler`), split rotating logs (`amnis.log` and `amnis-queries.log`, `2 MB` cap), canonical keys from `internal/platform/logger/constants.go`, and `crypto/rand` 24-hex `trace_id`.
- See [Amnis Logging Standard](logging-standard.md).

---

## 6. Testing & Quality Gates

- **No Production Mocks**: Mocks MUST live strictly in `internal/testutil/` (`rcitest`, `netstacktest`) or `*_test.go` files — never compiled into the production binary. Enforced by `TestNoProdMocks`.
- **Hermetic & Race-Clean Tests**: All tests run under `go test -race ./...` with zero external network or host filesystem mutations.
- **Fuzz Testing**: Parsers (`pkg/parsers`) and security boundaries (`internal/platform/network`) maintain native Go fuzz targets.
- **Local Pre-Commit (`lefthook.yml`) & Taskfile**: Every commit MUST pass:

```bash
task fmt             # gofumpt
task lint            # golangci-lint v2
task test            # go test -race ./... (including internal/meta AST guards)
task secrets:verify  # gitleaks + SOPS AES256_GCM header verification
govulncheck ./...    # Go 1.27.4 stdlib + dependency CVE scan
```

- **CI-Only Release Mandate**: Production and hardware testbench binaries are built exclusively by the GitHub Actions CI/CD pipeline (`ghcr.io/amnisproject/cross-builder` and `ghcr.io/amnisproject/mips-builder` with GoReleaser v2).

---

## See Also

- [AGENTS.md](https://github.com/AmnisProject/amnis/blob/main/AGENTS.md)
- [MIPS Compatibility Standard](mips-compatibility-standard.md)
- [Logging Standard](logging-standard.md)
- [Development & CI/CD Pipeline](../how-to/amnis-development-pipeline.md)
