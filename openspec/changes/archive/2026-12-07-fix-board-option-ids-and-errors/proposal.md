## Why

A decision posted with the option ids `A` and `B` fails inside Argus, and the caller only sees `board: invalid item or coordinator`. Takk v1.1.1 accepts uppercase ids, so Argus's rule is stricter than the board it fronts, and the bare error gives no way to tell which of dozens of checks failed.

## What Changes

- Decision option ids accept `^[A-Za-z0-9][A-Za-z0-9-]{0,39}$`, matched exactly, with `other` reserved in any letter case. This matches Takk v1.1.1.
- Every board invalid-request error names its cause and still matches `errors.Is(err, db.ErrHeraBoardInvalid)`.
- Takk's `invalid` message is forwarded whenever it is not empty, not only when it mentions a kind.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `coordinator-board`: option id rule; validation errors name their cause.

## Non-Goals

- Bumping the embedded Takk module. It stays at v0.11.0, which still allows lowercase ids only, so on the embedded board an uppercase id now passes Argus and is refused by Takk (with Takk's message) until that separate, on-hold bump lands. An external `[board] url` running v1.1.1 accepts it today.
- REST board routes keep their coded `invalid board request` response, so the web and macOS clients are unaffected.

## Impact

`internal/db` board validators, `internal/board` store and error mapping. Agent tools see longer error strings.
