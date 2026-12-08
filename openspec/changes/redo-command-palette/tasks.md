## 1. Matcher

- [ ] 1.1 `internal/fuzzy`: scoring per D2 with table tests (prefix, substring, subsequence, one-typo, synonyms, ranking)

## 2. Metadata

- [ ] 2.1 `actionMeta` (category, description, keywords, navigator override or disabled reason) for every action; completeness test
- [ ] 2.2 Per-context navigators (D1) with tests for each context
- [ ] 2.3 Key-less command registry with Add project, Run doctor and Open Settings category; tests

## 3. Palette UI

- [ ] 3.1 Row builder: all contexts plus commands; current context first; disabled rows with reasons; tests
- [ ] 3.2 Three-column layout with category rail and details pane; one-column fallback; render tests at 80x24 and 140x40
- [ ] 3.3 Input: typing filters, Tab cycles columns, Up/Down/Enter/Esc, paste; SimulationScreen smoke tests
- [ ] 3.4 Cross-context invocation: navigate, then invoke through the existing registry; smoke test (open palette on Tasks, pick a Settings action, land in Settings with the action applied)
- [ ] 3.5 Recent persistence (local) and in-memory in remote mode; tests

## 4. Wrap-up

- [ ] 4.1 uxlog `[palette] invoke <id> ctx=<ctx> navigated=<bool>` and `[palette] no-match "<query>"` (helps tune keywords)
- [ ] 4.2 README Reference: palette section describes categories and matching
- [ ] 4.3 Gotchas: navigators are per context; completeness test; key-less commands
- [ ] 4.4 `make pre-pr` green; archive the change in the same PR
