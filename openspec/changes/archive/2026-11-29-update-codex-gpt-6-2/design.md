## Context

This follows the repo's `update-agent-models` procedure. `agent.KnownModels` is the single source of truth for the model picker and for strict profile validation.

## Decisions

- **Add, don't replace.** The 6.2 ids are prepended to the Codex list and no ids are removed. Retiring old ids is a separate judgment call, and removing them would break any task pinned to one.
- **Tier mapping by description, not by name.** In the Codex model cache, `gpt-6.2-astra` is "our most capable model for complex coding and professional work" (heavy tier, paired with opus/fable) and `gpt-6.2-sol` is "fast, go-to model for coding and everyday work" (light tier, paired with sonnet). `gpt-6-luna` keeps the haiku tier.
- **Pricing source.** `gpt-6.2-sol` is $2 input, $0.10 cached, $2.50 cache write and $10 output per 1M tokens. No long-context surcharge is published for it, so it gets no long-context tier. `gpt-6.2-astra` is $8 / $0.40 / $10 / $40. Above 272K input tokens, input and cache rates double and output goes to 1.5x. These figures come from aggregator listings that cite OpenAI's model pages, and the rates file comments flag that they should be verified.
- **`foreignFlagshipHints`.** The hint fragment for the frontier tier is re-derived. "astra" still marks the frontier model in 6.2, so the hint stays unchanged.

## Risks

- If OpenAI publishes a long-context surcharge for `gpt-6.2-sol`, calls above 272K input tokens will be underpriced until someone adds the tier to the rates table.
