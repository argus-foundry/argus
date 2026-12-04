## Context

Aurora uses a translucent `--surface` token for frost effects. The Blocking pill currently uses that token for its foreground on a solid `--warn` background.

## Goals / Non-Goals

- Make the Blocking label readable at every viewport width.
- REST, TUI, and macOS are outside the scope of this web style fix.

## Decisions

Use Aurora's opaque dark `--bg` token as the foreground in the shared Blocking pill rule. Test the rendered label, foreground opacity, and contrast in the existing Decide browser suite.

## Risks / Trade-offs

The contrast depends on both palette tokens. The browser test measures the computed colors so it can catch future palette regressions.
