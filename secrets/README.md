# Amnis Secrets Management (SOPS + age)

All hardware testbench credentials, router targets, and real VPN profiles are encrypted at rest using **[Mozilla SOPS](https://github.com/getsops/sops)** and **[age](https://github.com/FiloSottile/age)**.

## Architecture & Security Invariants

1. **Private Key Isolation**: The private `age` key (`~/.config/sops/age/keys.txt` or `$SOPS_AGE_KEY_FILE`) lives strictly outside the repository and is never committed.
2. **Public Recipient Rule**: A local `.sops.yaml` (kept outside the public OSS repository) defines the `age` public key recipient and enforces encryption for `secrets/*.sops.yaml` and `secrets/*.sops.env`. Start from [`testbench.example.yaml`](testbench.example.yaml) for local lab setups.
3. **Git & Pre-Commit Enforcement**:
   - [`.gitignore`](../.gitignore) blocks all real secret files inside `secrets/` (only `*.example.*` and `README.md` are tracked in the public repository).
   - [`lefthook.yml`](../lefthook.yml) runs `sops-check` (verifying `ENC[AES256_GCM,...]` headers) and `gitleaks` before every commit.
4. **Native Testbench Integration**: `cmd/amnis-testbench` automatically detects and decrypts `*.sops.yaml` configurations in memory and expands `${ENV_VAR}` placeholders without writing plaintext files to disk.

## Common Commands (`Taskfile.yml`)

```bash
# Edit encrypted testbench YAML & VPN profiles in $EDITOR (auto re-encrypts on save)
task secrets:edit

# Edit encrypted environment variables in $EDITOR
task secrets:edit-env

# Verify all *.sops.* files are encrypted and run gitleaks across the workspace
task secrets:verify

# Run hardware validation testbench with SOPS secrets injected in memory
task testbench
```

