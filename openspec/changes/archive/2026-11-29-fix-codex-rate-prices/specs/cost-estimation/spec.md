## MODIFIED Requirements

### Requirement: Deterministic five-class per-model rate table, seeded and installed like diligence profiles

The system SHALL maintain a $/token rate table with five rate classes (fresh input, cache-write-1h, cache-write-5m, cache-read, output) per model identifier. Keys SHALL be either the model-alias strings already produced by `agent.ResolveModel` and surfaced as `RoleView.AppliedModel` (used by Claude accrual), or the provider-reported model identifier recorded in a session's own usage log (used by Codex rollout accrual, e.g. `gpt-6.1-sol`). A model with no rate entry SHALL yield no cost figure for usage priced under that model, for any accrual period observed while it lacked an entry, rather than a zero or an approximated figure.

A model entry MAY additionally declare a long-context tier: a `long_context_threshold` in input tokens plus a nested `long_context` block holding the same five rate classes. A pricer that prices individual calls SHALL apply the `long_context` rates to a call whose total input tokens (cached included) exceed the threshold, and the base rates otherwise. An entry with no threshold, or a threshold of 0, SHALL always use its base rates. Pricers that price aggregate deltas rather than individual calls (the Claude Stop-hook path) SHALL use the base rates.

The table SHALL be sourced from a `rates.toml` file, mirroring the diligence-profiles seed/install/precedence mechanism rather than an embedded Go map with a config-file override:

- A default `rates.toml` SHALL be committed in the repository and embedded into the binary at build time.
- The system SHALL install the embedded default to `~/.argus/rates.toml` when that path does not already exist, and SHALL NEVER overwrite an existing file at that path.
- An in-repo `rates.toml` (analogous to a profile's `RepoDir`) SHALL take precedence over the installed library copy when both are present.
- Unlike the profiles precedent's explicit-invocation-only install trigger, the system SHALL invoke the install step automatically (idempotently, at daemon startup or equivalent), since rate data is required for always-on accrual rather than an opt-in customization.
- Lookup SHALL re-read the file fresh on every access, with no caching and no separate reload mechanism, so a hand-edit takes effect on the next lookup.
- The embedded default SHALL include entries for `gpt-6-astra`, `gpt-6.1-sol`, `gpt-6.2-sol` and `gpt-6.2-astra` at OpenAI's published standard rates, each with a long-context tier. Each Codex entry's `cache_write_5m` SHALL hold OpenAI's 30-minute cache-write price and its `cache_write_1h` SHALL hold the 12-hour cache-write price.

Derived from: `internal/agent/agent.go` (`KnownModels`, `ResolveModel`), `internal/tui/hera_tiering.go` (`resolveHeraTier`, `RoleView.AppliedModel`), `internal/profiles/seeds.go` (`seedFS`, `SeedNames`), `internal/profiles/install.go` (`InstallDefaults`), `internal/profiles/load.go` (`Loader.locate`, `Loader.Load` — the pattern this requirement mirrors).

#### Scenario: A curated model produces a computed cost

- **WHEN** a role is resolved to a model identifier present in the rate table
- **THEN** its accrued cost is computed from its token-total deltas and that model's five rates, at the time each delta is observed

#### Scenario: An uncurated model produces no cost figure

- **WHEN** a role is resolved to a model identifier absent from the rate table (e.g. an opencode/custom/Pi backend's free-form model string)
- **THEN** no cost is accrued for that role for as long as it lacks a rate entry — not zero, not an approximation

#### Scenario: An existing rates.toml is never overwritten

- **WHEN** `~/.argus/rates.toml` already exists (an operator has hand-edited it, or a prior daemon startup already installed it)
- **THEN** the install step leaves it untouched, regardless of how it differs from the embedded default

#### Scenario: An in-repo rates.toml takes precedence

- **WHEN** both an in-repo `rates.toml` and the installed `~/.argus/rates.toml` are present
- **THEN** the in-repo copy is used for rate lookups

#### Scenario: A hand-edit takes effect without a restart

- **WHEN** an operator edits `~/.argus/rates.toml` (or the in-repo override) directly
- **THEN** the very next accrual-time pricing lookup reflects the edit, with no daemon restart and no explicit reload call

#### Scenario: A call above the long-context threshold uses long-context rates

- **WHEN** a per-call pricer prices a call with 300,000 total input tokens under a model whose entry declares `long_context_threshold = 272000` and a `long_context` block
- **THEN** every token class of that call is priced at the `long_context` rates

#### Scenario: A call at or below the threshold uses base rates

- **WHEN** a per-call pricer prices a call with exactly 272,000 total input tokens under the same model
- **THEN** the call is priced at the base rates

#### Scenario: A provider-reported model key is honored

- **WHEN** a Codex call is recorded under model `gpt-6.1-sol` and the rate table has a `gpt-6.1-sol` entry
- **THEN** the call is priced from that entry, regardless of the model alias Argus resolved for the task

#### Scenario: GPT-6 and GPT-6.2 Codex calls are priced from the embedded default

- **WHEN** a Codex call is recorded under model `gpt-6-astra`, `gpt-6.2-sol` or `gpt-6.2-astra` and the rate table in use is the embedded default
- **THEN** the call is priced from that model's entry rather than producing no cost figure

#### Scenario: A long GPT-6.2 Sol call is priced at its long-context rates

- **WHEN** a Codex call is recorded under model `gpt-6.2-sol` with more than 272,000 total input tokens and the rate table in use is the embedded default
- **THEN** the call is priced at `gpt-6.2-sol`'s long-context rates, not its base rates
