# Improve Apple Intelligence task titles

## Why

The on-device model turned “does this complex task naming request work now?” into `yes-request`. Slug validation accepted it even though it answered the question instead of naming the work.

## What changes

- Use an Apple-specific naming prompt that demonstrates turning questions into action-and-subject titles and permits abstention.
- Treat abstention as an unusable result and use the existing fallback. Leave the backend prompts and parsers unchanged.

## Frontend parity

TUI, web, and macOS share the naming path. No client or REST contract changes are needed.

## Non-goals

A general semantic quality filter or a change to model routing.
