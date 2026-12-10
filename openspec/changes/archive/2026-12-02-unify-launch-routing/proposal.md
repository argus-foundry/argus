# Unify launch routing

**Status: Draft — awaiting approval. No implementation authorized.**

## Why

Argus routes backend/account tiers using quota, then separately resolves models through task pins, diligence profiles and backend defaults. That cannot reliably choose between two subscription-backed models inside one Pi backend or explain which account's quota was used.

## What changes

- Introduce an opt-in launch policy over concrete backend, model and credential/quota bindings. Start with an ordered policy inside Pi; preserve explicit pins and existing diligence behavior.
- Share quota evaluation and decision explanations across launch paths and clients. Centralize reservation at commit, not preview. Migrate existing tier policies only after compatibility checks.
- Keep the concrete selection for the lifetime of a session. Separate intended route from observed model. Never rewrite Pi global settings or implicitly switch subscriptions mid-session.

## Impact

Backend routing, usage budget, config management, diligence profiles, Hera launch paths, daemon/supervisor start payload and REST. TUI, Web and macOS all consume the same preview and decision data. Named follow-ups: **routing-policy editor parity** (initial policy authoring is TOML-only on all three clients) and **Pi per-turn routing** (separate opt-in design, not required).
