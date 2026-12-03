## Summary

<!-- Briefly describe what this PR changes and why. -->

## Related Issue(s)

<!-- e.g. Closes #123 -->

## Type of Change

- [ ] Bug fix (non-breaking change fixing an issue)
- [ ] New feature (non-breaking change adding functionality)
- [ ] Documentation / ULM catalog update
- [ ] Refactor / CI / Infrastructure

## Engineering Checklist

- [ ] Reviewed [`AGENTS.md`](https://github.com/AmnisProject/amnis/blob/main/AGENTS.md) and [`CONTRIBUTING.md`](https://github.com/AmnisProject/amnis/blob/main/CONTRIBUTING.md)
- [ ] Clean Architecture DIP preserved (`internal/core/*` has no `rci`/`netstack`/`tui` imports)
- [ ] Any new 64-bit atomic fields (`atomic.Int64`/`Uint64`) are placed first in their struct (MIPS alignment)
- [ ] Logfmt-only logging (`slog.NewTextHandler` + canonical keys); zero `slog.NewJSONHandler`
- [ ] New `.go` files stay modular (target `< 200` lines, max `250` lines)
- [ ] Zero plaintext secrets, real VPN keys, or private router IPs in code or test fixtures

## Verification

Run locally before requesting review:

```bash
task lint
task test
task web:build
task lists:lint
task secrets:verify
```

<!-- Paste key test results or hardware verification notes below. -->
