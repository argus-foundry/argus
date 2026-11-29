## 1. Carry the rejection in the loaded config

- [ ] 1.1 Test: `FileLoader.Apply` sets `Config.ConfigFileError` (naming the path and error) for a syntax error, a `[git]` validation failure, and an unreadable file; it leaves the field empty for a missing file and clears it after the file is fixed
- [ ] 1.2 Add the runtime-only `Config.ConfigFileError` field (`toml:"-"`) and set/clear it in `FileLoader.Apply`

## 2. Fail closed at launch

- [ ] 2.1 Test: `BuildCmd` with `ConfigFileError` set routes signing through the helper (`commit.gpgsign=true`, `gpg.format=ssh`, `gpg.ssh.program`) and exports `ARGUS_GIT_SIGN_CONFIG_ERROR`, whatever `agent_commit_signing` says, and resolves no key
- [ ] 2.2 Test: without `ConfigFileError`, an inherited `ARGUS_GIT_SIGN_CONFIG_ERROR` is stripped and every existing policy behaves as before
- [ ] 2.3 Implement the fail-closed signing env in `internal/agent/git_policy.go` and wire it in `BuildCmd`, with a credential-free uxlog and slog line naming the task
- [ ] 2.4 Re-record the supervisor spawn-surface digest

## 3. Helper refusal

- [ ] 3.1 Test: `argus -Y sign` with `ARGUS_GIT_SIGN_CONFIG_ERROR` set fails non-zero, names `config.toml`, the error and `argus doctor`, writes no `.sig`, and never contacts the daemon; `-Y verify` still passes through
- [ ] 3.2 End-to-end test: a real `git commit` in a fixture repo with the fail-closed env fails and creates no commit
- [ ] 3.3 Implement the refusal in `cmd/argus/git_sign.go`

## 4. Loud surfaces

- [ ] 4.1 Test: doctor reports `BROKEN: config.toml rejected: <error>` for a rejected file under every policy, and `OFF` for a missing file
- [ ] 4.2 Simplify `agentSigningKeyStatusFromFile` and remove the now-unused `config.SelectsAgentKey`
- [ ] 4.3 Test: the status bar's persistent config warning renders when no transient notice is showing, yields to transient notices, and clears; the app's tick sets and clears it from `db.Config().ConfigFileError`
- [ ] 4.4 Implement `StatusBar.SetConfigWarning` and the tick wiring

## 5. Docs and gate

- [ ] 5.1 Gotcha bullet in `context/knowledge/gotchas/misc.md`; README Reference `[git]` row
- [ ] 5.2 `make pre-pr` green
- [ ] 5.3 Archive the change and validate all specs
