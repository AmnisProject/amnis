# Contributing to Amnis

Thank you for your interest in contributing to **Amnis**! We are building a resilient, zero-dependency VPN & policy-based routing engine for Keenetic routers, and we welcome contributions from the embedded Linux and Go communities.

Before opening a Pull Request, please review our engineering charter in [`AGENTS.md`](AGENTS.md), our [Code of Conduct](CODE_OF_CONDUCT.md), and the [Engineering Standards](docs/reference/engineering-standards.md).

---

## 🛠 Prerequisites & Local Setup

1. **Go 1.27.4+**: Required for local development and unit testing (`go.mod`).
2. **Task (`go-task`) & Lefthook**: Install developer tools and pre-commit hooks via:
   ```bash
   task install-tools
   ```

---

## Core Engineering Rules

1. **MIPSle Softfloat & 64-Bit Alignment**:
   - Every `atomic.Int64` or `atomic.Uint64` field **must** be the very first field in its struct (`8-byte aligned`). Misaligned 64-bit atomics cause `SIGBUS` panics on 32-bit MIPS (`MT7621`).
   - Enforced automatically by `TestMIPSAtomicAlignment` in `internal/meta/architecture_test.go`.
   - See [MIPS Compatibility Standard](docs/reference/mips-compatibility-standard.md).
2. **Logfmt-Only Logging (`slog.NewTextHandler`)**:
   - All operational logs must use `slog.NewTextHandler` with canonical keys from `internal/platform/logger/constants.go`.
   - `slog.NewJSONHandler` and raw `fmt.Print*` in business logic are prohibited and enforced by AST meta-tests (`internal/meta/`).
3. **File Granularity**:
   - Keep source files modular and focused (target < 200 lines, hard ceiling 250 lines).
4. **Zero Plaintext Secrets**:
   - Never commit real VPN private keys, preshared keys, or router IPs in unit test fixtures (`pkg/parsers/testdata/` uses synthetic RFC 5737 test addresses and `dGVzd...` dummy keys).
   - Real hardware testbench configs are encrypted using **SOPS + age** (`secrets/*.sops.yaml`).

---

## 🧪 Running Quality Gates

Every Pull Request must pass the full pre-commit suite:

```bash
# Format code with gofumpt
task fmt

# Run golangci-lint v2
task lint

# Run unit & meta tests with the race detector
task test

# Build & typecheck embedded Svelte 5 WebUI (if web/ changed)
task web:build

# Validate ULM 2.0 catalog lists, CIDRs & IPSet budgets (if lists/ changed)
task lists:lint

# Verify SOPS encryption & scan for accidental secrets with gitleaks
task secrets:verify

# Build VitePress documentation site (if docs/ changed)
task docs:build
```

---

## 📝 Commit Convention

We follow **Conventional Commits** (`feat`, `fix`, `refactor`, `docs`, `test`, `ci`, `chore`):

```text
feat(dns): add direct UDP fallback when local AGH upstream times out
fix(rci): use KeeneticOS 5+ 'ip no name-servers' syntax on ISP interface
```

---

## License

By contributing, you agree that your contributions will be licensed under **GNU AGPL-3.0-only** (see [LICENSE](LICENSE)).

