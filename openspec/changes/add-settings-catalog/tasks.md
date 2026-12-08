## 1. Registry core

- [ ] 1.1 Entry type, `Type` (bool, int, string, path, enum, duration, list) and `Editability` and `Tier` enums; validator signature
- [ ] 1.2 `defaultAt(path)` reflection over `DefaultConfig()` with tests
- [ ] 1.3 Completeness test: walk `config.Config` `toml` tags; fail on uncatalogued leaves; exclusion list with reasons

## 2. Entries

- [ ] 2.1 Catalogue every key, one file per category: defaults, ui, sandbox, kb, api, voice, hera, board, chrome, resident, devstack, bounce_recovery, supervisor, bridge, argus, secrets, git, agents
- [ ] 2.2 One `custom_editor` entry each for backends, projects, accounts, keybindings, project_accounts and tier lists
- [ ] 2.3 Description floor test for essential and recommended tiers

## 3. Resolve and write

- [ ] 3.1 `Resolve(cfg, sources)` returning value, default and source; tests for the default, settings and config.toml layers
- [ ] 3.2 `Set(store, key, raw)` with validation and the config.toml refusal; tests
- [ ] 3.3 `GET /api/settings/catalog`; httptest

## 4. Docs

- [ ] 4.1 Generator and README markers; staleness test
- [ ] 4.2 Replace the hand-written Reference config table with the generated block (keep the example `config.toml` snippet for map collections)

## 5. Wrap-up

- [ ] 5.1 uxlog `[settings] set <key> source=<src>` on writes; slog in the daemon
- [ ] 5.2 Gotcha: new config field means a new catalog entry, or the build fails
- [ ] 5.3 `make pre-pr` green; archive the change in the same PR
