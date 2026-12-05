# Fix Pi skill slash commands

## Why

The web New Task prompt and mobile compose bar currently complete Pi skills as `/name`. Pi invokes skills as `/skill:name`, at the start of its input.

## What changes

- Publish Pi’s `/skill:` insertion prefix from the shared backend family registry, including for custom-named Pi backends.
- In both web inputs, offer Pi skill suggestions on a leading `/` or `/skill:<filter>`; accepting inserts `/skill:<name> ` without submitting. Preserve other backends’ triggers and behavior.
- The TUI’s shared-prefix New Task prompt will also insert `/skill:<name>`; macOS already decodes the prefix as a string and has no skill picker.

## Non-goals and named follow-ups

- **Native Pi skill catalog:** this change corrects invocation syntax for the existing suggestion catalog. Discovering Pi-only resources and excluding Claude-only suggestions is separate work; the picker is not a live view of Pi’s command menu.
- **Native-client skill picker discovery:** bare-slash discovery for Pi in the TUI and a macOS skill picker are follow-ups. Native terminal input continues to use the CLI’s own command menu.
