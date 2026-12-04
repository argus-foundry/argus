## Why

Pi already receives Argus's embedded Agent Skills and MCP tools. It needs a discoverable workflow for turning “write an Argus artifact” into a rendered page saved to the current task, with Claude.ai publishing available by explicit request.

## What Changes

- Add a portable `argus-artifact` builtin skill and a short discovery hint in the shared artifact routing guidance.
- Default to saving self-contained HTML through `artifact_register`. Support opening or revealing a registered artifact and explicitly requested Claude.ai publication or updates.
- Preserve the local file when MCP is unavailable and use the saved task copy and user-selected options when the publishing account is unavailable.

## Capabilities

- `skill-provisioning` adds the builtin skill and specifies its artifact workflow.

## Impact

- Pi uses its existing `--skill` and MCP configuration. Other backends with builtin skill delivery receive the same manifest.
- The supervisor spawn surface advances so a running supervisor with the older builtin bundle is detected.
- Registration uses the existing task artifact REST surface and viewers in Argus Web and the TUI. The native macOS app has no artifact viewer. Native macOS artifact viewing is a follow-up outside this skill change.
- Existing artifact MCP schemas, REST endpoints, scheduling, and handoff workflows are outside this change.
