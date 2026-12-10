## 1. Repo generation

- [ ] 1.1 Embedded assets: `go.mod`, `greet/greet.go`, `greet/greet_test.go` (one failing case), `README.md`, `TOUR.md`
- [ ] 1.2 `playground.Create(dir)`: git init on `main`, local `commit.gpgsign=false`, fixed author, initial commit, no remote; test with `t.TempDir()` and `HOME` set
- [ ] 1.3 Idempotency: an existing healthy playground is left untouched; a corrupt one is reported, not overwritten

## 2. Registration

- [ ] 2.1 `playground` project column (additive migration); project payload field
- [ ] 2.2 Register the project with name clash handling; tests
- [ ] 2.3 Settings Projects badge; render test
- [ ] 2.4 PR actions on playground tasks report "playground has no remote"

## 3. Lifecycle commands

- [ ] 3.1 `argus playground create|reset|remove`; reset refuses while tasks run; remove confirms, then deletes through the normal task delete path
- [ ] 3.2 `POST/DELETE /api/playground`; httptest

## 4. Wrap-up

- [ ] 4.1 uxlog `[playground] create/reset/remove` with outcome
- [ ] 4.2 README Reference: CLI and REST rows; gotcha on D3 and D4
- [ ] 4.3 `make pre-pr` green; archive the change in the same PR
