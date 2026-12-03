# Amnis Development & CI/CD Pipeline

This guide defines the local development workflow, quality gates, and Triple-Track CI/CD release pipeline for Amnis.

---

## 1. Local Developer Loop

### Prerequisites
- **Go 1.27.4+** (host architecture for local tests and linting).
- **Task (`go-task`)** and **Lefthook** (`task install-tools`).
- **SOPS + age** for editing encrypted testbench credentials (`secrets/*.sops.*`).

### Standard Commands (`Taskfile.yml`)

```bash
task fmt             # Format Go source files with gofumpt
task lint            # Run golangci-lint v2 across all packages
task test            # Run unit, race (-race), and AST meta-invariant tests
task web:build       # Run svelte-check and build embedded Vite 6 Svelte 5 SPA
task lists:lint      # Validate lists/catalog.yaml, CIDRs, bypass conflicts & IPSet budgets
task docs:build      # Build static VitePress documentation site
task secrets:verify  # Verify SOPS AES256_GCM headers and run Gitleaks
task build           # Build local host binary to bin/amnis (dev loop only)
task check-all       # Run the full lefthook pre-commit suite
```

### Pre-Commit Quality Gates (`lefthook.yml`)
Every `git commit` enforces:
1. `gofumpt` formatting check.
2. `gitleaks` secret detection (`.gitleaks.toml` with default rules + custom AWG key/UAPI/`vpn://` rules).
3. `golangci-lint run ./...` (`.golangci.yml` v2).
4. `govulncheck ./...` (zero known stdlib or dependency CVEs).
5. `go test -race ./...` (including all AST architectural guards in `internal/meta/`).
6. `goreleaser check` when `.goreleaser.*.yaml` files are staged.
7. SOPS encryption verification when `secrets/*.sops.*` are staged.

---

## 2. Triple-Track CI/CD Architecture

Amnis runs on GitHub Actions (`github.com/AmnisProject/amnis`) using purpose-built Docker images in `build/docker/` (published to `ghcr.io/amnisproject/`):

| Docker Image | Dockerfile | Toolchain | CI Jobs |
| :--- | :--- | :--- | :--- |
| `ghcr.io/amnisproject/cross-builder:latest` | `build/docker/Dockerfile.cross` | Go **1.27.4**, **Zig CC 0.17.0**, `GoReleaser` v2.19.0, `svu`, `syft`, `cosign` | `release-amd64`, `release-arm64` |
| `ghcr.io/amnisproject/mips-builder:latest` | `build/docker/Dockerfile.mips` | **Tailscale Go 1.27.4** (`tailscale.go1.27`), `GoReleaser` v2.19.0, `syft`, `cosign` | `build-amneziawg-go-mipsle`, `release-mipsle` |

Rebuild builder images locally with:

```bash
task ci-image-build
```

### Why Zig CC + Tailscale Go?
- **AMD64 & ARM64 (`cross-builder`)**: Vanilla Go 1.27.4 + Zig CC (`musl` static linking) yields zero-glibc-dependency static binaries with full compiler optimizations.
- **MIPSle Softfloat (`mips-builder`)**: Linux Kernel 4.9 on MediaTek `MT7621` lacks `futex_time64` syscalls (`ENOSYS -89`) used by modern `musl`/CGO and vanilla Go runtimes. Production MIPS releases are therefore compiled with `CGO_ENABLED=0 GOARCH=mipsle GOMIPS=softfloat -tags=tailscale_go,netgo,osusergo` using **Tailscale Go 1.27.4**, which includes Kernel 4.9 futex and memory-pressure patches.

### CI-Only Release Mandate
Manual local cross-compilation is strictly prohibited for production releases and hardware validation. Local cross-builds (`GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -o /dev/null ./cmd/amnis`) are permitted exclusively as compile-time sanity checks.

---

## 3. Release & Supply Chain Security

1. **Tag-Driven Releases (`.github/workflows/release.yml`)**: Pushing a `v*` tag triggers `web-build` + `build-amneziawg-go` (`arm64`/`mipsle` with `header_protection_key` gate) -> `release-amd64` -> `release-arm64` + `release-mipsle` (`.tar.gz` + Entware `.ipk`).
2. **Per-Architecture Checksums & SPDX SBOMs**:
   - `.goreleaser.amd64.yaml` -> `checksums-amd64.txt` + `*.sbom.json` (SPDX JSON)
   - `.goreleaser.arm64.yaml` -> `checksums-arm64.txt` + `*.sbom.json` + `aarch64-3.10.ipk` (bundles verified `amneziawg-go` v3.1+)
   - `.goreleaser.mipsle.yaml` -> `checksums-mipsle.txt` + `*.sbom.json` + `mipsel-3.4.ipk` (bundles verified `amneziawg-go` v3.1+)
3. **Keyless Cryptographic Signing & Attestations**: Every checksum file is signed via **Sigstore Cosign OIDC** (`checksums-<arch>.txt.bundle`), and release artifacts receive **GitHub Build Provenance Attestations** (`actions/attest-build-provenance@v2`).
4. **Static GitHub Pages Distribution (`.github/workflows/pages.yml`)**: Publishes VitePress Docs (`/`), the SHA-256 ULM 2.0 OTA list feed (`/lists/manifest.json` via `cmd/amnis-feedgen`), and the Entware `opkg` repository (`/opkg/`).

---

## 4. Repository Layout

```text
cmd/
  amnis/                 # Production router binary entry point & subcommands
  amnis-feedgen/         # SHA-256 ULM 2.0 OTA list feed generator
  amnis-testbench/       # SSH hardware validation orchestrator
internal/
  core/
    config/              # Canonical constants, validation, atomic config store
    devices/             # RCI hotspot tracker, MAC policies, ConntrackAccountant
    dns/                 # Pure UDP+TCP DNS snooping micro-proxy
    setup/               # Unified setup engine shared by CLI Dual Wizard & WebUI
    supervisor/          # Service lifecycle, prober, awg0 watchdog, PBR reconciler
    telemetry/           # Lock-free Hub & /proc/ipset/VPN providers
    ulm/                 # ULM 2.0 catalog, Lazy Radix-Tree, L3 CIDR engine, shadow cache
    vpn/                 # Native RCI, System Wireguard* Relay & Userspace UAPI provisioners
  platform/
    api/                 # Opt-in LAN Control API (bcrypt, CSRF, SSE, OTA, async ops)
    atomicfs/            # Crash-safe atomic file writer
    deploy/              # Embedded S96amnis init script deployment
    keenetic/            # KeeneticOS audit, NDM hook, RCI DNS snapshot/cleanup
    logger/              # Logfmt slog + 2 MB RotatingWriter + crypto/rand trace IDs
    netstack/            # Unified vishvananda/netlink PBR, IPSet, LinkMonitor, Firewall (AMNIS_QUIC/DEVICES)
    network/             # AST Guard (SSRF, redirect, size, path policy)
    rci/                 # HTTP RCI client, flex JSON decoders, Split Wi-Fi
    tui/                 # Zero-dependency native ANSI wizard & status views
    webui/               # //go:embed static bridge for the Svelte 5 SPA
  sysctx/                # Thread-safe system context cache
  testutil/              # Test-only programmable mocks (rcitest, netstacktest)
  meta/                  # AST architectural & MIPS invariant tests
lists/                   # Declarative ULM 2.0 catalog (catalog.yaml + 13 curated lists)
web/                     # Embedded Svelte 5 + Vite 6 + TypeScript WebUI source
pkg/parsers/             # Public AmneziaWG 3.1+ Mode A INI & vpn:// parser
build/docker/            # Triple-track CI Dockerfiles
scripts/install.sh       # Entware router installer (fail-closed SHA-256)
```

## See Also
- [MIPS Compatibility Standard](../reference/mips-compatibility-standard.md)
- [Hardware Validation Pipeline](hardware-validation-pipeline.md)
- [Engineering Standards](../reference/engineering-standards.md)
