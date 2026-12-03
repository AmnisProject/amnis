---
description: "Non-negotiable engineering standards for Go development targeting MIPS32r2 softfloat (MT7621) on Linux Kernel 4.9."
---

# MIPS Compatibility Standard

## 1. Executive Mandate

This specification defines **non-negotiable** engineering rules for all Go code and build pipelines targeting MIPS32 hardware in Amnis (primarily MediaTek MT7621 routers such as Keenetic Giga KN-1011 running Linux Kernel 4.9 with 128 MB RAM). Violating these constraints causes immediate `SIGILL` (Illegal Instruction), `SIGBUS` (Bus Error), or Kernel 4.9 futex deadlocks on production routers.

---

## 2. Target Hardware & Mandatory Softfloat Rule

- **Architecture**: MIPS32 Release 2, Little Endian (`GOARCH=mipsle`).
- **FPU**: **Absent** on MT7621 / MIPS 24Kc–1004Kc cores. Compiling with hard-float triggers immediate `SIGILL`.
- **Mandatory Go Flags**:

```bash
GOOS=linux
GOARCH=mipsle
GOMIPS=softfloat
```

- **Mandatory Zig CC Flags (when CGO is required)**:

```bash
CC="zig cc -target mipsel-linux-musl -msoft-float -mcpu=mips32r2"
CXX="zig c++ -target mipsel-linux-musl -msoft-float -mcpu=mips32r2"
```

---

## 3. 64-Bit Atomic Alignment (`SIGBUS` Prevention)

On 32-bit MIPS, the Go allocator only guarantees 4-byte alignment for arbitrary struct fields, while atomic 64-bit operations require **8-byte alignment**. Placing an `atomic.Int64` or `atomic.Uint64` after a smaller field can place it at an offset not divisible by 8 and panic with `SIGBUS`.

### Mandatory Struct Layout Rule

Every `atomic.Int64`, `atomic.Uint64`, or 64-bit field accessed atomically **MUST be placed at the very top of its struct** (offset 0), with consecutive 64-bit atomic fields grouped together first:

```go
// Correct — 64-bit atomics are first (8-byte aligned)
type DNSStats struct {
    QueriesTotal atomic.Uint64
    MatchedTotal atomic.Uint64
    ListenAddr   string
}

// Incorrect — guaranteed misalignment risk on 32-bit MIPS
type BrokenStats struct {
    ListenAddr   string
    Enabled      bool
    QueriesTotal atomic.Uint64 // MISALIGNED!
}
```

### Automated Enforcement

`TestMIPSAtomicAlignment` in `internal/meta/architecture_test.go` inspects every struct across the entire repository via Go AST and fails `task test` if any `atomic.Int64` or `atomic.Uint64` field appears after a non-64-bit field.

---

## 4. Toolchain Tracks (Go 1.27.4 & Tailscale Go 1.27.4)

Amnis enforces a unified language level (`go 1.27` in `go.mod`) across three CI Docker images built on **Go 1.27.4**:

| Target | Toolchain | Build Tags | CI Docker Image |
| :--- | :--- | :--- | :--- |
| `linux/mipsle` (`softfloat`) | **Tailscale Go 1.27.4** (`tailscale.go1.27` branch) | `-tags=tailscale_go,netgo,osusergo` | `ghcr.io/amnisproject/mips-builder:latest` |
| `linux/arm64` & `linux/amd64` | **Upstream Go 1.27.4** + Zig CC | `-tags=netgo,osusergo` | `ghcr.io/amnisproject/cross-builder:latest` |
| Unit tests / lint / vulncheck | **Upstream Go 1.27.4** | — | GitHub Actions `ubuntu-latest` |

### Why Tailscale Go Is Mandatory for MIPS

- **Kernel 4.9 Futex Patches**: Tailscale Go includes MIPS Kernel 4.9 fixes for `-89 ENOSYS` handling in `futex_time64` and `FUTEX_PRIVATE_FLAG` fallback, preventing recursive futex deadlocks during thread initialization (`mcommoninit`).
- **Preemption Guard**: `cmd/amnis/main.go` sets `GODEBUG=asyncpreemptoff=1` in `init()` when `runtime.GOARCH == "mipsle"` and `GODEBUG` is unset.
- **CI-Only Release Mandate**: Manual local `GOARCH=mipsle go build` is permitted only as a compile sanity check during development; production releases and hardware testbench binaries MUST be built exclusively by CI (`ghcr.io/amnisproject/mips-builder:latest` + GoReleaser v2).

---

## 5. Binary Size & Memory Footprint Discipline

Keenetic MIPS routers typically have 16–32 MB flash (or Entware USB storage) and 128 MB RAM:

- **Stripped Builds**: Always compile releases with `-trimpath -ldflags="-s -w"`.
- **No Heavy UI Dependencies**: Amnis uses a zero-dependency Native ANSI CLI (`internal/platform/tui/`), achieving **~15 MB VmRSS** and **`< 1 MB` Go heap** on KN-1011.
- **Userspace Tunnel Memory Cap**: `UserspaceProvisioner` runs bundled `amneziawg-go` with `WG_PROCESS_FOREGROUND=1`, `GOGC=200`, and `GOMEMLIMIT=24MiB` (~5 MB VmRSS).
- **ULM Lazy Radix Tree**: Leaves are allocated lazily on terminal domain nodes to keep 100k+ domains well inside 128 MB RAM.
- **UPX Caution**: UPX `< 4.2.2` corrupts MIPS binaries (`SIGSEGV`). Production GoReleaser archives ship uncompressed stripped binaries inside `.tar.gz`.

---

## 6. Kernel 4.9 Networking Constraints

1. **8-Bit Routing Table IDs**: Kernel 4.9 limits policy routing table IDs to `< 255`. Amnis uses canonical **`Table 100`** (`Priority 90`, `fwmark 0x64/0xff`).
2. **Legacy Netfilter Only**: `iptables` (with `-w` xtables lock wait) and `ipset` (**Protocol 6**, `hash:net`, Revision 1, `maxelem 131072`) via `github.com/vishvananda/netlink` are the ONLY production data plane. `nftables`, `io_uring`, eBPF, and XDP are unavailable on Kernel 4.9.
3. **NDM-to-Kernel Name Normalization**: Translate Keenetic RCI names (`Bridge0` -> `br0`, `Wireguard0` -> `nwg0`) before Netlink/iptables calls.
4. **RTNETLINK Interface Synchronization**: Kernel link creation lags slightly behind RCI responses. `netstack.WaitInterface` subscribes to RTNETLINK link events (zero TOCTOU race) before configuring routes/rules.
5. **Flexible RCI Decoding (`internal/platform/rci/flex/`)**: KeeneticOS 4.x and 5.x return polymorphic JSON types (string vs object `ndm`, fractional `"used/total"` memory, `"yes"/"no"` booleans); always decode via `flex`.

---

## 7. Stabilization Summary (Lessons Learned)

Full historical chronology is preserved in [MIPS Stabilization Chronicle](../research/mips-stabilization-chronicle.md):
- `v0.7.4`–`v0.8.8`: Upstream Go 1.23–1.26 crashed immediately on Kernel 4.9 with `futexwakeup returned -89` -> `SIGSEGV`.
- `v0.9.0`: Temporary relief with Go 1.18, superseded by building **Tailscale Go from source** (`tailscale.go1.25`, now upgraded to **`tailscale.go1.27` = Go 1.27.4**).
- `v0.48.2`–`v0.49.1`: Verified 66-hour zero-leak soak on KN-1011 (`MT7621`, KeeneticOS 5.1.5, Kernel 4.9) with bundled `amneziawg-go` 3.1+ Mode A.

---

## See Also

- [MIPS Stabilization Chronicle](../research/mips-stabilization-chronicle.md)
- [Development & CI/CD Pipeline](../how-to/amnis-development-pipeline.md)
- [Engineering Standards](engineering-standards.md)
