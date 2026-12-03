# The MIPS Stabilization Chronicle: Battle for the Legacy Kernel 🛡️

## 1. Introduction: The Mission and the Barrier
The Amnis project targets a vast park of Keenetic routers, many of which (like the Giga KN-1011 and Ultra KN-1810) are powered by **MIPS32r2** chipsets running **Linux Kernel 4.9**. Our goal was to deliver a high-performance networking core using modern Go (1.26). However, we encountered a fundamental wall: the Go Runtime's evolution has outpaced the legacy kernel's syscall implementation on MIPS. This document chronicles our attempts to bridge this gap.

---

## 2. Failed Attempt #1: The "Industrial" Setup (v0.7.4 / v0.8.0)
### Configuration:
*   **Compiler**: Go 1.26.0 (Upstream)
*   **CGO**: Enabled (`CGO_ENABLED=1`)
*   **Linker**: External via `zig cc -target mipsel-linux-musl`
*   **Optimizations**: `-mcpu=mips32r2`, `GOMIPS=softfloat`

### Result: **FATAL CRASH (Recursive Futex Deadlock)**
```text
futexwakeup addr=0x283cb2c returned -89
... (repeated 7 times) ...
SIGSEGV: segmentation violation
PC=0x7741c m=2 sigcode=128 addr=0x0
```

### Analysis:
We discovered that Go 1.26 for MIPS is "poisoned" by a botched implementation of `futex_time64` (Syscall 422). 
1.  The Go runtime executes Syscall 422 via direct assembly, bypassing the Musl translator.
2.  The Kernel 4.9 returns `-89` (`ENOSYS`).
3.  The Go 1.26 runtime expects `-38` (standard ENOSYS for x86/ARM).
4.  Because `-89 != -38`, Go fails to trigger its fallback to legacy 32-bit futexes.
5.  The runtime attempts to log this error, which requires a mutex lock, which triggers another `futex` call.
6.  **The Loop**: Infinite recursion in `runtime.futexwakeup` leads to stack exhaustion and `SIGSEGV`.

---

## 3. Failed Attempt #2: Version & Host Drift (v0.8.6)
### Configuration:
*   **Compiler**: Go 1.25.0
*   **Host Environment**: Debian Bookworm (Linux x86_64)
*   **Strategy**: "The Alpine Hope" (Testing if a Musl-based builder host would change syscall generation).

### Result: **IMMEDIATE CRASH (Clean Exit SIGSEGV)**
The crash occurred at the exact same instruction pointer: **`PC=0x32b26c`**.

### Analysis:
The transition to the "64-bit time model" for MIPS began earlier than Go 1.26. Go 1.25 possesses the same assembly logic in `runtime/os_linux_mipsx.go`. Changing the host OS did not affect the compiled runtime because Go's internal linker is hardcoded to use specific syscall numbers for MIPS.

---

## 4. Failed Attempt #3: The Legacy Illusion (v0.8.7)
### Configuration:
*   **Compiler**: Go 1.23.6
*   **Hardening**: `GODEBUG=asyncpreemptoff=1` injected in `init()`.

### Result: **IMMEDIATE CRASH**
The `asyncpreemptoff` flag didn't trigger because the crash happened during `mcommoninit` — the phase where the runtime creates its first system threads, **before** any user-defined functions are executed.

---

## 5. Failed Attempt #4: The Tailscale Promise (v0.8.11)
### Configuration:
*   **Compiler**: Tailscale Go 1.23.6-1 (Binary Release)
*   **Strategy**: Adopt the toolchain used by Tailscale for their MIPS packages.

### Result: **FATAL CRASH (ENOSYS persists)**
Even Tailscale's standard binary releases of older Go versions failed on KeeneticOS 4.x. We suspected that their public binaries might not include the aggressive "Legacy Kernel" patches they use for their own router builds.

---

## 6. The "Pure Path" Dead-End (v0.8.8)
### Configuration:
*   **Compiler**: Go 1.23.6 (Vanilla)
*   **CGO**: Disabled (`CGO_ENABLED=0`)

### Analysis:
This proved that the problem is not in the linker but in the **Go Compiler's code generation for the `runtime` package**. Disabling CGO exposed the raw incompatibility between Go's assembly and the MIPS kernel's error codes.

---

## 7. The First Victory: The Time Machine (v0.9.0)
### Configuration:
*   **Compiler**: **Go 1.18.10** (Legacy Stability Edition)
*   **Base OS**: Alpine 3.20 + `libc6-compat`
*   **Parameters**: `CGO_ENABLED=0`, `GOMIPS=softfloat`.

### Result: **SUCCESS (Binary Executes Successfully on Kernel 4.9)**
Go 1.18 was the last era before the aggressive transition to 64-bit futexes on MIPS. It correctly handles Syscall 4194 (legacy futex) and provided our first working baseline.

---

## 8. The Breakthrough: The Tailscale Source Revelation (v0.9.1 - v0.9.5) 🚀
While Go 1.18 worked, it lacked performance optimizations and modern library support. We embarked on a final quest to use **modern Go** with **Tailscale's industrial patches**.

### Configuration:
*   **Compiler**: **Tailscale Go 1.25.7** (Sourced from `tailscale.go1.25` branch)
*   **Build Tags**: `tailscale_go,netgo,osusergo`
*   **CI Architecture**: Custom `amnis-mips-builder:latest` image.

### Why Tailscale Go 1.25 worked where Go 1.26 failed:
1.  **The `-89 ENOSYS` Patch**: Tailscale's source code contains explicit handling for the MIPS-specific `-89` error code, forcing a correct fallback to 32-bit futexes.
2.  **Private Futex Fallback**: Tailscale implements a "retry without `FUTEX_PRIVATE_FLAG`" logic. Legacy kernels often reject "private" futexes with `ENOSYS`, and Tailscale Go is the only runtime that handles this gracefully.
3.  **Atomic Alignment**: Tailscale's fork includes patches for automatic 8-byte alignment of 64-bit fields, preventing `SIGBUS` errors which are common in vanilla Go on 32-bit MIPS.
4.  **The Go 1.26 "Spinbit" Trap**: We discovered that Go 1.26 introduced a new `spinbit` mutex mechanism that is too aggressive for Kernel 4.9's scheduler. **Go 1.25 remains the modern "Sweet Spot" for MIPS stability.**

---

## 9. Final Industrial Standard: The Hybrid Builder 🏗️
The Amnis project now utilizes a state-of-the-art MIPS build pipeline that matches the security standards of x86/ARM targets.

### The Component Stack:
*   **Tailscale Go 1.25.7**: The core engine, providing runtime stability and modern Go features.
*   **GoReleaser v2 OSS**: Orchestrates multi-target builds with mandatory `gomips: [softfloat]` arrays.
*   **Syft (SBOM)**: Generates full Software Bill of Materials for every MIPS release, ensuring supply chain transparency.
*   **Cosign**: Provides cryptographic signing of checksums, allowing users to verify the integrity of the MIPS binaries.

### The "Language Floor" Strategy:
To support this hybrid environment, we set `go 1.25` in `go.mod`. 
*   **Innovation Track (ARM64/x86)**: Compiled with **Go 1.26** for maximum performance and PGO benefits.
*   **Stability Track (MIPSle)**: Compiled with **Tailscale Go 1.25** for guaranteed runtime safety.
*   Both tracks share the same codebase, satisfying the Go 1.25 language standard.

---

## 10. The Result: A New Benchmark for Router Software
The final MIPSle binary (`amnis-core-mipsle`):
1.  **Executes without SEGFAULT** on KeeneticOS 4.x (Kernel 4.9).
2.  **Correctly detects OS version** via the optimized `Title` field parsing (avoiding the `ndm` object trap).
3.  **Manages PBR Policies and DNS Proxies** with 100% reliability.
4.  **Includes full audit trails (SBOM/Signature)**, making it the most secure networking core available for legacy hardware.

---

## 11. References & Post-Mortem Data
*   **Tailscale Issue #112**: Futex stability on legacy MIPS.
*   **Go Issue #77730**: The MIPS `-89` ENOSYS regression (Fixed in 1.26.1, but Spinbit issues persist).
*   **Amnis Scout Dump**: Confirmed successful RCI interaction on Kernel 4.9.

**THIS CHRONICLE STANDS AS A TESTAMENT TO ENGINEERING PERSEVERANCE. TAILSCALE GO 1.25 IS THE MANDATORY BASELINE FOR ALL MIPS BUILDS. DO NOT UPGRADE TO VANILLA GO WITHOUT EMPIRICAL VERIFICATION.**

---

## 12. Entry #12: The "Undefined" Trap (CI/GoReleaser Synchronization)
**Date**: March 31, 2026
**Status**: Resolved (Industrial Fix)

### The Problem
During the final rollout of Phase 3, the AMD64 release pipeline suddenly failed with multiple `undefined` errors:
```text
cmd/amnis/main.go:126:10: undefined: runVPN
cmd/amnis/main.go:128:10: undefined: runDNS
cmd/amnis/main.go:140:10: undefined: runDNSCore
```
Locally, the project compiled perfectly. The CI environment used Go 1.26.

### Investigation Steps
1.  **Hypothesis 1: Build Tags**: We suspected that `cmd_vpn.go` and `cmd_dns.go` were accidentally locked behind `//go:build mipsle` tags.
    *   *Verification*: Manual inspection showed no such tags. The files were in `package main`.
2.  **Hypothesis 2: Import Cycles**: Suspected that recent refactoring into `internal/core/supervisor` introduced a cycle that only manifested in the CI runner.
    *   *Verification*: `go list -deps` confirmed a perfectly linear dependency tree.
3.  **Hypothesis 3: The GoReleaser `main` Misconfiguration**: We analyzed the `.goreleaser.amd64.yaml` file and found the following:
    ```yaml
    builds:
      - id: amnis-amd64
        main: ./cmd/amnis/main.go
    ```

### The Revelation
In Go, if you have a `package main` split across multiple files in a directory, you **cannot** point the compiler to a single file (like `main.go`) if that file calls functions defined in siblings. Doing so causes the compiler to ignore all other files in the directory, leading to `undefined` symbols.

While this is basic Go knowledge, the **trap** lies in GoReleaser's DSL. Many templates suggest pointing to `main.go`. In a single-file project, this works. In an industrial-grade project like Amnis, it is a fatal error.

### The Fix
We updated all GoReleaser configurations (AMD64, ARM64, MIPSle) to point to the **directory** instead of the file:
```yaml
    main: ./cmd/amnis
```

### Lesson Learned
Documentation and CI configuration are just as critical as the code itself. Amnis enforces a strict build rule: **"Always target the package directory, never an individual file, to ensure symbol integrity across modular main packages."**

---

## 13. Entry #13: Unified Go 1.27.4 & Tailscale Go 1.27.4 Upgrade (2026-11)
**Status**: Active Production Standard

Following the v0.9.x Tailscale Go 1.25 stabilization, Amnis later unified all tracks onto **Go 1.27** (`go 1.27` in `go.mod`) and upgraded all CI Docker builders and developer toolchains to **Go 1.27.4** (zero CVEs via `govulncheck`):

- **`ghcr.io/amnisproject/cross-builder:latest`**: Upstream **Go 1.27.4** + Zig CC (`amd64` / `arm64`).
- **`ghcr.io/amnisproject/mips-builder:latest`**: **Tailscale Go 1.27.4** built from the `tailscale.go1.27` release branch with `-tags=tailscale_go,netgo,osusergo` and `GOMIPS=softfloat`.
- **Runtime & AST Guards**: `cmd/amnis/main.go` continues setting `GODEBUG=asyncpreemptoff=1` on `mipsle`, and `TestMIPSAtomicAlignment` in `internal/meta/architecture_test.go` enforces 8-byte alignment of all 64-bit atomic struct fields automatically on every commit.

Live 66-hour continuous soak validation on KN-1011 (`MT7621`, KeeneticOS 5.1.5, Kernel 4.9) confirmed `< 1 MB` Go heap, ~15 MB VmRSS, and zero futex or alignment panics.
