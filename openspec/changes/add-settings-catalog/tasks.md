## 1. Registry core

- [ ] 1.1 Entry type, `Type` (bool, int, string, path, enum, duration, list) and `Tier` (`ui`, `config_file`) enum; `Editor` field; derived config.toml location; validator signature
- [ ] 1.2 `defaultAt(path)` reflection over `DefaultConfig()` with tests
- [ ] 1.3 Completeness test: walk `config.Config` `toml` tags; fail on uncatalogued leaves; exclusion list with reasons

## 2. Entries

- [ ] 2.1 Catalogue every key, one file per category: defaults, ui, sandbox, kb, api, voice, hera, board, chrome, resident, devstack, bounce_recovery, supervisor, bridge, argus, secrets, git, agents
- [ ] 2.2 One entry naming its dedicated editor each for backends, projects, accounts, keybindings, project_accounts and tier lists
- [ ] 2.2a Profile-file entries (archetype models, panel, rigor) with a profile location; defaults from the embedded seeds
- [ ] 2.2b Optional-configuration groups: title, explanation and default summary; test that every `config_file` entry has exactly one group
- [ ] 2.3 Description floor test for every entry; tier test capping `ui` at 25 (target about 20)

## 3. Resolve and write

- [ ] 3.1 `Resolve(cfg, sources)` returning value, default and source; tests for the default, settings and config.toml layers
- [ ] 3.2 `Set(store, key, raw)` with validation, the config.toml refusal and the config-file-tier refusal naming the config.toml location; tests
- [ ] 3.3 `GET /api/settings/catalog`; httptest

## 4. Docs

- [ ] 4.1 Generator and README markers; staleness test
- [ ] 4.2 Replace the hand-written Reference config table with the generated block (keep the example `config.toml` snippet for map collections)

## 5. Wrap-up

- [ ] 5.1 uxlog `[settings] set <key> source=<src>` on writes; slog in the daemon
- [ ] 5.2 Gotcha: new config field means a new catalog entry, or the build fails
- [ ] 5.3 `make pre-pr` green; archive the change in the same PR
