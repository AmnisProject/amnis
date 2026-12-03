---
description: "YAML and SOPS contract for cmd/amnis-testbench single-target hardware validation runs."
---

# Testbench Configuration Specification

This document defines the YAML contract for `cmd/amnis-testbench` (see [`secrets/testbench.example.yaml`](https://github.com/AmnisProject/amnis/blob/main/secrets/testbench.example.yaml)). Real hardware configs MUST be encrypted at rest with SOPS + age (`secrets/*.sops.yaml`); `amnis-testbench` decrypts `*.sops.yaml` files directly in memory.

## Required Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `target.host` | `string` | Router SSH hostname or IP address. |
| `target.user` | `string` | Entware SSH username (typically `root`). |
| `target.key` | `string` | Path to SSH private key (`~/.ssh/id_ed25519`). |
| `target.arch` | `string` | Target router architecture (`mipsle` or `arm64`). |
| `target.entware_prefix` | `string` | Entware root prefix (`/opt`). |
| `artefacts.binary_url` | `string` | GitHub Releases tarball URL (`amnis_<version>_linux_<arch>.tar.gz`). |
| `artefacts.checksum_url` | `string` | Matching `checksums-<arch>.txt` URL (verified via `sha256sum -c -` fail-closed). |
| `artefacts.preset` | `string` | Local path to JSON setup preset uploaded for headless `amnis setup --preset`. |
| `scenarios` | `[]string` | Ordered stage list executed by the runner (`preflight`, `upload`, `install`, `probe`, `start`, `collect`, `teardown`). |
| `budget.total_duration` | `duration` | Hard wall-clock timeout for the entire run (e.g. `10m`). |
| `budget.stress_duration` | `duration` | Duration for soak/stress checks (e.g. `2m`). |
| `output.bundle_dir` | `string` | Local output directory for run bundles (`runs`). |

## Optional Fields

| Field | Type | Description |
| :--- | :--- | :--- |
| `target.port` | `int` | Entware SSH port (default `222`). |
| `target.single_target` | `bool` | Explicit single-device run marker (`true`). |
| `artefacts.signature_url` | `string` | Optional Sigstore Cosign bundle URL (`checksums-<arch>.txt.bundle`). |
| `artefacts.local_binary` | `string` | Optional local CI-built tarball path for offline validation (manual local cross-builds remain prohibited). |

## Execution Semantics

- One target router is validated per invocation; multi-device validation runs `amnis-testbench` once per device config (KN-1011 MIPSle + KN-1811 ARM64).
- All SSH commands apply POSIX single-quote escaping (`shellQuote`) to prevent command injection.
- `uploadStage` verifies SHA-256 (`sha256sum -c -`) before unpacking `.tar.gz` archives into `/opt/sbin/amnis` (and bundled `/opt/bin/amneziawg-go` when present).
- `collectStage` runs `amnis collect` on the router and fetches the diagnostic tarball into `runs/<timestamp>/`.
- `Reporter` writes per-stage telemetry and status summaries to `runs/<timestamp>/result.json`.

---

## See Also

- [Hardware Validation Pipeline](../how-to/hardware-validation-pipeline.md)
- [Secrets Management](https://github.com/AmnisProject/amnis/blob/main/secrets/README.md)
