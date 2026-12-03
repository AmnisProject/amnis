# Hardware Validation Pipeline (Entware / Keenetic)

This guide documents the SSH-driven hardware validation pipeline executed by `cmd/amnis-testbench/` against physical Keenetic routers.

---

## 1. Prerequisites

### Developer Workstation
| Requirement | Minimum | Notes |
| :--- | :--- | :--- |
| Go toolchain | `1.27.4` | Used to run `cmd/amnis-testbench` on the host. |
| `task` | `3.x` | Executes `task testbench`. |
| `sops` + `age` | `3.9+` | Decrypts `secrets/testbench.sops.yaml` in memory. |
| `ssh` | OpenSSH 9+ | Key-based authentication (`BatchMode=yes`). |

### Reference Hardware Matrix
| Device | Arch | SoC | Kernel | Role |
| :--- | :--- | :--- | :--- | :--- |
| **Keenetic Giga (KN-1011)** | `mipsle` (`softfloat`) | MediaTek MT7621A | 4.9.x | MIPS32 low-end reference |
| **Keenetic Ultra (KN-1811)** | `arm64` | MediaTek MT7986 / MT7622 | 4.9.x | ARM64 reference |

> [!IMPORTANT]
> Production release validation **must** deploy official CI-built release archives (`binary_url` + `checksum_url`) from GitHub Releases (`github.com/AmnisProject/amnis/releases`). Local cross-compilation for release validation is prohibited.

---

## 2. Configuration (SOPS + age)

Create and encrypt your target configuration from [`secrets/testbench.example.yaml`](https://github.com/AmnisProject/amnis/blob/main/secrets/testbench.example.yaml):

```bash
cp secrets/testbench.example.yaml secrets/testbench.sops.yaml
task secrets:encrypt
task secrets:edit
```

Key fields (see [Testbench Config Spec](../reference/testbench-config-spec.md) for the complete schema):

```yaml
target:
  host: "${AMNIS_TESTBENCH_HOST}"
  port: 222
  user: "root"
  key: "~/.ssh/id_ed25519"
  arch: "mipsle"
  entware_prefix: "/opt"
  single_target: true

artefacts:
  local_binary: ""
  binary_url: "https://github.com/AmnisProject/amnis/releases/download/v1.0.0/amnis_1.0.0_linux_mipsle_softfloat.tar.gz"
  checksum_url: "https://github.com/AmnisProject/amnis/releases/download/v1.0.0/checksums-mipsle.txt"
  preset: "testdata/preset-basic.json"

scenarios:
  - preflight
  - upload
  - install
  - probe
  - start
  - collect
  - teardown

budget:
  total_duration: "10m"
  stress_duration: "2m"

output:
  bundle_dir: "runs/latest"
```

---

## 3. Running the Testbench

```bash
task testbench
# or directly:
go run ./cmd/amnis-testbench --config secrets/testbench.sops.yaml
```

All remote SSH commands and paths are POSIX single-quoted (`shellQuote`), and `budget.total_duration` is enforced via `context.WithTimeout`.

---

## 4. Pipeline Stages

`Runner.Run` executes the stages listed in `scenarios:` (or all default stages when `"all"` is specified):

| Stage | Remote Action | Pass Criterion |
| :--- | :--- | :--- |
| `preflight` | Verifies SSH reachability, `uname -m`, `/opt/bin`, and creates `/opt/etc/amnis`, `/opt/var/amnis`, `/opt/tmp`. | Exit `0`. |
| `upload` | Downloads `binary_url` and `checksum_url`, verifies `sha256sum -c -`, unpacks `.tar.gz` (or transfers `local_binary` atomically), sets `0755`, and uploads `preset.json`. | Checksum matches and binary installed. |
| `install` | Executes `/opt/bin/amnis setup --preset /opt/etc/amnis/preset.json`. | `amnis.json`, `100-amnis-dns`, `S96amnis`, and `amnis.env` written. |
| `probe` | Executes `/opt/bin/amnis probe`. | Router inventory & readiness reported. |
| `start` | Starts `/opt/etc/init.d/S96amnis start`, verifies `/var/run/amnis.pid` and `ipset list amnis_unlock`. | Daemon live and kernel set present. |
| `collect` | Runs `/opt/bin/amnis collect -o /opt/tmp/amnis-testbench-diag.tar.gz` + `amnis status`, fetches archive to `<bundle_dir>/amnis-diag-dump.tar.gz`, removes remote temp file. | Archive downloaded locally. |
| `teardown` | Executes `/opt/bin/amnis service uninstall --full` and asserts `100-amnis-dns` and `S96amnis` are removed. | Clean router state restored. |

---

## 5. Output Artefacts

Each run writes `<output.bundle_dir>/result.json`:

```json
{
  "timestamp": "2026-11-25T10:00:00Z",
  "verdict": "green",
  "status": "green",
  "stages": [
    { "name": "preflight", "ok": true, "message": "target=... arch=mips" },
    { "name": "upload", "ok": true, "message": "uploaded=/opt/bin/amnis" }
  ]
}
```

Diagnostic archives (`amnis-diag-dump.tar.gz`) contain live router configs, `iptables-save`, `ipset list amnis_unlock`, routing tables, and rotating logs. Keep `runs/` gitignored and never commit bundles.

## See Also
- [Testbench Config Specification](../reference/testbench-config-spec.md)
- [Hardware Profiles](../research/hardware-profiles.md)
- [Secrets Management](https://github.com/AmnisProject/amnis/blob/main/secrets/README.md)
