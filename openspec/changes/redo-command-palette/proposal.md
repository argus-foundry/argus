## Why

The ctrl+k palette is the natural place to learn and reach Argus actions, but today it falls short:

- It lists only actions for the current context (plus globals), so most actions are invisible from wherever you are.
- It filters by case-insensitive substring of the label alone (`internal/tui/commandpalette.go` `refilter`), so you have to guess the exact wording: "kill" does not find "destroy task", and "nuke" does not find cleanup.
- It has no structure to browse, and no way to run commands that have no key, such as setup, the tutorial, adding a project, or running doctor.

Onboarding leans on "press ctrl+k to find anything", so the palette has to live up to that promise.

## What Changes

- **Every action reachable.** The palette lists every keymap action from every context, plus a registry of key-less commands. Actions for the current context come first. An action from another context runs after navigating there (for example, a Settings action switches to the Settings tab first; a task-list action switches to Tasks with the same task selected), or is shown disabled with a one-line reason when no safe navigation exists ("needs an open diff").
- **Browse by category.** At 100 columns or wider, the palette uses three columns: categories (All, Recent, Tasks, Agent view, Projects & coordinators, Board, Files & diff, Settings, Navigation, Setup & help), actions, and a details pane (bound key, description, context, disabled reason). Narrower terminals get one list with category headers. Tab cycles columns; typing always goes to the search field.
- **Fuzzy, synonym-tolerant matching.** A shared `internal/fuzzy` matcher scores word-prefix matches above contiguous-substring matches, and those above subsequence matches. It matches against the label, keywords (synonyms), category, action ID and bound key, and tolerates one typo per word of 4 or more characters. Each action gains keyword synonyms (destroy: kill, delete, remove, nuke; prune: clean, tidy; and so on).
- **Recent first.** The last 10 invoked palette rows are stored and shown under Recent, and they rank first for an empty query.
- **Metadata lives in the keymap.** `internal/tui/keymap` gains an `actionMeta` table (category, description, keywords, and a navigator or disabled-reason rule) beside `defaultSpecs` and `actionLabels`. A completeness test fails when any action lacks it. The help overlay and README stay generated from the same source.
- The existing Hera pane literal rows (fullscreen, copy) remain, now with categories.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `command-palette`: the row list becomes comprehensive and categorized, filtering becomes fuzzy with synonyms, metadata gains categories, keywords and descriptions, key-less commands are added, and cross-context invocation navigates first.

## Impact

- `internal/tui/commandpalette*.go` (rewrite), `internal/tui/keymap` (actionMeta, completeness test), new `internal/fuzzy` (also used by `add-catalog-settings-surfaces`), a command registry used by `add-argus-init` and `add-tui-tutorial` to add "Run setup" and "Start tutorial".
- No dependencies; can ship first.
- Frontend parity: the macOS palette (`AppState.actions`) and the web global-hotkey surface are named follow-ups, `mac-palette-categories` and `web-palette`. They can reuse the categories and keywords if the keymap metadata is exported over REST later; that export is itself part of those follow-ups.
