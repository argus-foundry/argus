## 1. Model

- [x] 1.1 Test: `BuildModel` drops an explicit link whose bridge role is nuked; `BoardNavigation` lists the child as a top-level row with no parent
- [x] 1.2 Test: a link whose bridge role is archived (not nuked) is kept and `BoardNavigation` still omits the branch
- [x] 1.3 Implement the link pruning in `BuildModel` after roles and orchestrators load

## 2. Daemon

- [x] 2.1 Test: decision link for a coordinator whose sub-team bridge worker was nuked mints a ticket and the Takk board is synced visible with no parent

## 3. TUI

- [x] 3.1 Test and implement: `openBoardDecisions` maps `board_not_visible` to "This team's board is hidden from the rail" and logs it

## 4. Finish

- [x] 4.1 Add a gotcha to `context/knowledge/gotchas/hera-view.md` about explicit links to nuked bridge roles
- [ ] 4.2 `make pre-pr` passes
- [x] 4.3 Archive the change into base specs in the same PR
