## Context

Coordinator headers and nested bridges already support exact board landing and own needs-input signals. The remaining exclusion is the decision-only `BoardJumpable` predicate used by the model; the envelope uses broader `BoardAttention` eligibility.

## Goals / Non-goals

- Match hopper board candidates to every colored envelope, preserving the coordinator-board toggle, normal needs-input paths, deduplication and exact-row landing.
- Non-goals: change keybindings, REST contracts, or board acknowledgement behavior. Frontend follow-ups are `mac-board-attention-hopper` (extend Shift+Cmd+J beyond session needs-input) and `web-board-attention-hopper` (add an equivalent hopper).

## Decisions

Keep the existing BoardJump model projection and make BoardJumpable delegate to BoardAttention. This avoids duplicated eligibility rules and preserves existing attention counting, fold reveal, popup traversal and excursion identity tracking. Replacing the rail with a fresh header selection path is unnecessary: that path already exists.

## Risks / Trade-offs

- FYIs now join the ring along with actions → intentional match with the visible envelope; read, resolved, deferred, todo and trigger-pending work stay excluded.
- Hand-built tests can bypass model projection → include model-backed predicate tests and real-item rail/page regressions.
