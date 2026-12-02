## Implementation

- [x] Share Pi launch model/provider selection between command building and prelaunch. Preserve existing overrides and true resume behavior.
- [x] Gate Ollama prelaunch on the explicit Pi provider. Pass the selected model ID, and log the prelaunch decision and outcome.
- [x] Add tests for Sonnet defaulting, override precedence, hosted launch without Ollama, custom Ollama tags, provider flags, and resume. Use isolated fixtures and mock Ollama.
- [x] Update the README reference and Pi/Ollama gotchas. Verify the shared path and run tests.
- [x] Bump the supervisor spawn surface and update its manifest and recorded digests.
- [x] Archive this change with the implementation before merge.
