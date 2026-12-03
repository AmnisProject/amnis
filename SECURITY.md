# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in **Amnis** (such as a DNS leak vector, firewall bypass, RCI command injection, WebUI auth/CSRF flaw, or credential exposure), please report it privately via [GitHub Security Advisories](https://github.com/AmnisProject/amnis/security/advisories/new) rather than opening a public issue.

---

## Secrets & Credential Architecture (SOPS + age)

Amnis enforces a strict **Zero-Plaintext-Secrets** standard across the repository:

1. **SOPS + age Encryption at Rest**:
   - Local hardware testbench configurations (`secrets/testbench.sops.yaml`, `secrets/testbench.sops.env`) are excluded from the public repository (see [`secrets/testbench.example.yaml`](secrets/testbench.example.yaml)) and encrypted with AES-256-GCM via **[Mozilla SOPS](https://github.com/getsops/sops)** and **[age](https://github.com/FiloSottile/age)**.
   - A local `.sops.yaml` file defines the public `age` recipient key; private keys (`~/.config/sops/age/keys.txt`) never enter any repository.
   - `cmd/amnis-testbench` decrypts `*.sops.yaml` configurations directly in memory.
2. **Synthetic Test Fixtures Only**:
   - Unit test fixtures in `pkg/parsers/testdata/` use RFC 5737 documentation IP ranges (`198.51.100.0/24`, `203.0.113.0/24`) and synthetic base64 keys (`dGVzd...`).
3. **Automated Pre-Commit & CI Guards**:
   - [`lefthook.yml`](lefthook.yml) and [`Taskfile.yml`](Taskfile.yml) (`task secrets:verify`) run **Gitleaks** ([`.gitleaks.toml`](.gitleaks.toml)) and verify `ENC[AES256_GCM,...]` SOPS headers before every commit.
   - Dependency and standard-library vulnerabilities are scanned via `govulncheck ./...`.

---

## Release Supply Chain Security

- **CI-Only Release Mandate**: Production binaries (`linux_mipsle_softfloat`, `linux_arm64`, `linux_amd64`) are built exclusively in hermetic CI containers (`GoReleaser v2` + `Zig CC` + `Go 1.27.4` / `Tailscale Go 1.27.4`).
- **SBOM & Checksums**: Every release publishes per-architecture SHA-256 checksums (`checksums-<arch>.txt`) and SPDX JSON SBOMs (`*.sbom.json`) attested with **Sigstore Cosign**, verified fail-closed by `scripts/install.sh`, `amnis update`, and `cmd/amnis-testbench`.

