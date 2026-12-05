## 1. Bump

- [x] 1.1 `make takk-bump VERSION=v0.10.0`
- [x] 1.2 Set `embed.Options.TaskBoards` from shared constants wherever Argus builds options
- [x] 1.3 Handle the publish-kind 409 with a clear logged error

## 2. Agent-facing kinds

- [x] 2.1 `hera_board_kinds` tool and `Store.HeraBoardKinds`
- [x] 2.2 Accept custom kinds in post, update and list; pass Takk's kind rejections through
- [x] 2.3 Orientation "Board kinds" section via a provider seam
- [x] 2.4 Default kind list includes the task kind

## 3. Tests and docs

- [x] 3.1 Tests for kinds output, custom post, rejected kind, disabled board, orientation, publish conflict
- [x] 3.2 hera skill, README tool table, docs/board.md Kinds paragraph, board-service gotchas
