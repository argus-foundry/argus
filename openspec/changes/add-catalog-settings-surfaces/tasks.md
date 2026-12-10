## 1. TUI rows

- [ ] 1.1 Map `ui` entries to rail categories; test no key renders twice and no `config_file` entry renders outside the Config file category
- [ ] 1.1a Config file category: every `config_file` entry read-only, grouped by catalog category; details strip shows the config.toml location; Enter and reset are no-ops; render and key tests
- [ ] 1.2 Row rendering: value, default suffix, toml badge; render tests
- [ ] 1.3 Details strip (fixed 4 lines); render test
- [ ] 1.4 Type-specific editing through `catalog.Set`; validation error display; tests per type
- [ ] 1.5 Restart-required indicator driven by the catalog flag

## 2. Actions

- [ ] 2.1 `settings.reset_default` and `settings.search` in keymap `defaultSpecs` and `actionLabels`; `keymap.Resolve` cases; `help_test.go` assertions; README keybinding table
- [ ] 2.2 Cross-category search pseudo-category; Esc restores; smoke test

## 3. Web

- [ ] 3.1 `PUT /api/settings` validates through the catalog and refuses config-file keys; tests
- [ ] 3.2 SPA "Editable settings" (editable) and "Config-file settings" (read-only) sections from `/api/settings/catalog`; bump `SW_VERSION`; workspace or SPA test

## 4. Wrap-up

- [ ] 4.1 uxlog `[settings] edit/reset <key>`
- [ ] 4.2 Gotchas: bespoke rows suppress catalog duplicates; remote mode is read-only for host-only keys
- [ ] 4.3 `make pre-pr` green; archive the change in the same PR
