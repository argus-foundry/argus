## 1. Config defaults

- [ ] 1.1 Tests: `DefaultConfig()` has an empty `Board.HumanName`, empty `KB.MetisVaultPath`, no pi model, and no codex `EnvVars`
- [ ] 1.2 Change `DefaultConfig` and `DefaultMetisVaultPath` callers; keep vault discovery unchanged
- [ ] 1.3 `config.ResolveHumanName(cfg, probes)` (`id -F`, then git `user.name`, then `You`); table tests; use it in `internal/daemon/board.go` bootstrap

## 2. launchd label

- [ ] 2.1 Change `launchagent.Label`; derive `BoardRestartCommand` from it; update fixtures
- [ ] 2.2 Install migration: boot out and delete the legacy plist if present; test with a fake launchctl seam
- [ ] 2.3 Add the `launchd.legacy_label` warn check to the prereq catalog (if `add-prerequisite-checks` has landed; otherwise a doctor line)

## 3. Wrap-up

- [ ] 3.1 PR body: Aaron's config.toml overrides (human_name, metis_vault_path, pi model, codex env_vars with the full backend block)
- [ ] 3.2 README Reference: update any example showing the old label or vault path
- [ ] 3.3 Gotcha: empty `human_name` means derive; legacy label migration lives only in install
- [ ] 3.4 `make pre-pr` green; archive the change in the same PR
