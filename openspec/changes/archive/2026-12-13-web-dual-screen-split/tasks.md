## 1. Browser regression coverage

- [x] 1.1 Use Playwright and Chromium display-feature emulation to cover unequal segments, hinge clearance, Tasks and Projects navigation, and an open terminal across posture changes.
- [x] 1.2 Verify single-segment phone and desktop behavior, and cover the stacked-segment fallback.

## 2. Web shell layout

- [x] 2.1 Align Tasks and its detail pane to the reported segment bounds while preserving terminal resizing and mobile keyboard geometry.
- [x] 2.2 Align the Projects rail and board or session to the same bounds without changing ordinary Projects navigation.
- [x] 2.3 Record the viewport and resize gotchas in `context/knowledge/gotchas/web-remote.md`.

## 3. Verification and release

- [x] 3.1 Rebase onto master and bump `SW_VERSION` past the value on that base.
- [x] 3.2 Run the browser regressions and `make pre-pr`. Archive the change into the base spec in the same PR and validate OpenSpec before committing.
