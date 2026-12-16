# Changelog

All notable changes to Looper Agent are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow
[Semantic Versioning](https://semver.org).

## [v1.12.2] — 2026-12-16

### Fixed

- OpenAI Responses streams now finish at the terminal event. Empty streams
  and streams that close before that event report an unexpected EOF so
  callers can recover without accepting partial output.
- The panel reads explicit tool outcomes and falls back to text detection
  for older traces. It shows elapsed time from the call to its result.
- Runs stopped by a tool now have a label, filter and separate count in
  the dashboard. The failure filter uses the status emitted by the loop.

## [v1.12.1] — 2026-12-15

### Security

- Updated klauspost/compress to v1.20.2, gRPC to v1.83.1, OpenTelemetry
  to v1.47.0 and AWS eventstream to v1.7.8 to address dependency advisories.
  The public provider APIs and minimum Go version are unchanged.

## [v1.12.0] — 2026-12-15

### Added

- Inline PDF input for Anthropic Messages, OpenAI Responses and OpenAI
  Chat Completions. Attachments keep their position among text and images.
- `message.MIMETypePDF` and `SupportsPDF() bool` on the Anthropic, OpenAI
  and Google translators. These report encoding support independently
  of the selected model or gateway.

### Changed

- Updated Google Gen AI to v1.82.0. Gemini continues to send inline documents.

## [v1.11.0] — 2026-12-09

### Added

- OpenAI GPT-6.2 Astra and Sol, Google Gemini 4 Carbon, Neon and Hydrogen,
  and Anthropic Claude Fable 5.2 and Mythos 5.2 support with Standard token prices.
- Shared reasoning settings expose `xhigh`, `max` and explicit `none` on
  compatible models. Gemini 3 and 4 requests use native thinking levels.

### Changed

- Updated the Go SDKs to OpenAI v3.111.0, Anthropic v1.84.0 and
  Google Gen AI v1.81.0. OpenAI and Anthropic stay on the SDK majors used
  by Looper's public connector options.

### Fixed

- Synchronous agent runs now forward the configured reasoning effort.
- Gemini 4 replies keep thought summaries separate from answer text and
  replay signed text and tool-call IDs across turns.

## [v1.10.2] — 2026-11-06

### Fixed

- **A tool call cut off by `max_tokens` is answered with an error instead of
  running with `{}`.** The Anthropic provider marks it `Truncated` and the
  loop tells the model the call was cut and should be split.
- **`final_response` no longer swallows sibling tool calls.** When the model
  closes and calls other tools in the same response, those tools run, the
  close is refused with "read their results, then close", and the loop goes
  on without spending a retry.
- **Anthropic: thinking blocks are passed back unchanged** (with their
  signature, including empty `display: "omitted"` blocks), as the API
  requires inside a tool-use turn. If an enforced account rejects them after
  the tool set or prefix changed, the provider retries once without them.
- **Anthropic: mid-run system messages stay in place** as mid-conversation
  `system` messages on models that accept them, instead of rewriting the
  top-level system prompt.
- **Anthropic: `is_error` is sent on failed tool results.**
- **Anthropic: non-streaming requests cap `max_tokens` at 16384**, so the
  fallback after a failed stream is not refused by the SDK.

### Added

- **Anthropic: `CacheMessages` breakpoint option** — a moving cache
  breakpoint on the last message (plus a lookback marker when needed), so
  the conversation history is read from cache. Prefix order is tools →
  system → messages.
- **Anthropic: streaming requests to Claude 5 models default to
  `max_tokens` 64000** when the caller did not set one.

## [v1.10.1] — 2026-11-05

### Fixed

- **Anthropic: a tool call without arguments no longer kills the run.**
  A tool with no parameters streams no `input_json_delta`, so its input was
  an empty `json.RawMessage`; the next request could not serialise the
  history (`unexpected end of JSON input`) and every call after it failed.
  Empty or non-JSON input (a call cut off mid-stream) is now sent as `{}`,
  in the stream, the non-stream path and the history translation.

### Added

- Pricing for Claude Haiku 5.5 (with its above-100K-tokens tier), Claude
  Sonnet 5.5, GPT-6.1 Sol and GPT-6.1 Terra.

## [v1.10.0] — 2026-10-07

### Changed

- **The panel reads runs from Postgres on demand.** With `PostgresDSN`
  the panel no longer loads every run into memory at boot nor polls the
  store to sync replicas: summary and costs are SQL aggregates, run and
  chat lists read projection columns (never the `record` jsonb), and a
  run's full record loads only for its detail. Memory holds only
  in-flight runs, dropped once their final snapshot is written; an event
  for a run another replica started loads it from Postgres. The
  stuck-run sweep runs in SQL. On a 6,300-run store (1.7 GB of records)
  the panel goes from 1.9 GB of heap and 9 s to boot to 2 MB and
  instant boot. The folder store and in-memory mode keep the old path.
- `/api/state/runs` and `/api/state/chats` take `?limit=` and cap at the
  newest 2,000 runs.
- Migration `20261007000001_read_projections` adds the `input`,
  `output_preview`, `turns`, `fallback_calls` and `providers` columns
  and backfills them from `record` — a one-off pass over the table on
  the first boot (12 s on the store above).

## [v1.9.2] — 2026-09-23

Pricing and model-currency release: gpt-6, Claude Opus 5.5 and Claude
Fable 5.1, and long-context price tiers. Every rate was re-read from the
vendors' official pricing pages on 2026-09-23; the URLs sit next to each
provider's block in `telemetry/modelcosts.go`.

### Added

- **Long-context price tiers.** `telemetry.CostConfig.Tiers`
  (`[]PriceTier{AboveInputTokens, input, output, cached, cache_write}`)
  bills a call at higher rates once its prompt — `Usage.InputTokens`,
  cached reads and writes included — is strictly larger than the
  threshold, as OpenAI does above 272K tokens and Gemini Pro above 200K.
  The highest tier the prompt exceeds wins; a zero tier rate keeps the
  base one. JSON stays backward compatible (`"tiers"` is optional in
  `looper.json` `model_costs`) and the zero value is flat pricing.
- **gpt-6 pricing**: `gpt-6-astra` 10.00 / 50.00, `gpt-6-sol` 2.00 /
  10.00, `gpt-6-luna` 0.10 / 0.50, each with 0.1x cache reads, 1.25x
  cache writes and its published >272K row. gpt-5.6, gpt-5.5, gpt-5.4
  and gpt-5.4-pro get their long-context tiers too.
- **Claude Opus 5.5 / Fable 5.1 / Mythos 5.1**: `claude-opus-5-5` 4.00 /
  20.00 with 0.20 cache reads (0.05x), `claude-fable-5-1` and
  `claude-mythos-5-1` 10.00 / 50.00 with 0.25 cache reads (0.025x).
  Before, the prefix lookup billed them as Opus 5 and Fable 5.
- `gemini-3.7-flash`, `gemini-3.8-flash`, and the >200K rates of
  `gemini-2.5-pro` and `gemini-3.1-pro`.
- **gpt-6 routing.** Behind a base URL (the chat/completions path) gpt-6
  ids get `max_completion_tokens`, as gpt-5.x does. Against
  api.openai.com `APIAuto` already sends them to `/v1/responses`.
- **OpenAI cache writes are reported.** `Usage.CacheWriteTokens` is
  filled from `cache_write_tokens` on both API surfaces, so gpt-5.6+ cache
  writes bill at their 1.25x rate instead of as plain input. Pre-5.6
  models have no write premium and their table rows say so.

### Changed

- **The loop prices every call on its own.** `RunResult.Cost`,
  `RunResult.Providers[].Cost` and the `MaxUSD` checks (streaming path
  included) used to hand the cost model each `(provider, model)` bucket's
  summed usage; with tiers that would have billed every call of a long
  run at the long-context rate. Flat-priced totals are unchanged.
- **Opus 5.5 and Fable / Mythos 5.1 fall back to `tool_choice: auto`**
  when the request forces a tool (`ToolChoiceRequired` /
  `ToolChoiceSpecific`): those models return 400 for `"any"` / `"tool"`.
  Other models, unknown ids included, still receive the forced choice.
- Repriced from the official pages: **`claude-sonnet-5` 2.00 / 10.00**
  (the launch price is now its standard price), **`gpt-5.6-sol` 4.00 /
  20.00** (promotional "at least through November 21, 2026"),
  **`gemini-3.6-flash` 0.75 / 3.75** (through 2026-12-31, then 1.50 /
  7.50), `gemini-3-flash` 0.50 / 3.00 (listed again as
  `gemini-3-flash-preview`).

### Fixed

- Siblings the family-prefix lookup was mispricing now have their own
  rows: `gpt-5.4` (2.50 / 15.00, was billed as gpt-5), `gpt-5.4-mini`,
  `gpt-5.4-nano`, `gpt-5.4-pro` (30.00 / 180.00, was 1.25 / 10.00),
  `gpt-5.5-pro`, `gpt-5.2`, `gpt-5.2-pro`, `gpt-5.3-codex`, `gpt-5-pro`,
  `o1-pro`, `o3-pro` and `gpt-4o-2024-05-13`. `claude-3-5-haiku-*`
  matched no key at all and reported $0.
- The README's `model_costs` example used per-token values; rates are per
  1M tokens.

### Notes — pricing

- Anthropic has no long-context premium on current models (4.6+ bill the
  1M window flat). `cache_write` is the 5-minute-TTL rate: the provider
  only sets the default TTL and `Usage` has one write bucket. Register the
  2x input rate yourself if you send 1-hour breakpoints.
- The long-context cached-input rate of gpt-5.6 Terra / Luna, gpt-5.5 and
  gpt-5.4 applies the pages' "2x input" rule to cached input too, as the
  rows OpenAI does publish (gpt-6, gpt-5.6 Sol) do. `gpt-5.5-pro` stays
  flat: the page labels it "<272K context length" without a long-context
  rate.
- Still UNVERIFIED (not on the vendors' pages, kept so callers keep a
  non-zero estimate): `o1-mini`, `gemini-3-pro`, `claude-3.5-sonnet`,
  `claude-3-opus`. `o1` and `o3-mini` are listed again and verified.
- Not modelled: batch / flex, fast mode, regional or data-residency
  uplifts, Gemini audio input and cache storage.

## [v1.9.1] — 2026-09-15

Open-weights models were being made to think the same thought over and over.
A measured build on `deepseek/deepseek-v4.1-flash` through OpenRouter spent
751k output tokens across 185 calls (mean 4,057, peak 39k) where gpt-5.6 on
the Responses API spent 121k across 121 (mean 701) — because the
OpenAI-compatible provider threw the model's reasoning away between tool
steps and the model re-derived its whole plan every time.

### Added

- **`openai.WithRequestOptions(opts...)`** — extra SDK client options for the
  OpenAI-compatible provider, applied after the API key and base URL, the
  same hook the Anthropic provider already had. It is the only way to hand
  the SDK an `http.Client` (a transport that logs every HTTP attempt makes
  the SDK's own silent retries visible) or to change its retry budget with
  `option.WithMaxRetries`.
- **`openai.WithOpenModelReasoning(cfg)`** — thinking for an open-weights
  model behind an OpenAI-compatible endpoint, in one option: ask for it
  (`Effort` / `MaxTokens` / `Enabled`), echo it back (`PassBack`), surface
  it (`Trace`). `Wire` picks the dialect: `ReasoningWireOpenRouter` (request
  `reasoning: {…}`, response `reasoning` + `reasoning_details`) or
  `ReasoningWireReasoningContent` (request `reasoning_effort`, response and
  echo-back `reasoning_content` — DeepSeek native, LM Studio, vLLM). Only
  the chat-completions path honours it; the Responses API has its own
  reasoning surface and ignores it.
- **`message.Message.Reasoning` / `.ReasoningDetails`**, with
  `NewAssistantMessageWithReasoning` and
  `History.AddAssistantMessageWithReasoning`. The details array is stored
  verbatim — entries carry signatures computed over those exact bytes.
  Existing constructors leave both empty, so nothing new appears in a
  history that never asked for reasoning.
- **`provider.LLMResponse.ReasoningDetails` / `StreamChunk.ReasoningDetails`.**
  On a stream the field is set only on the final chunk, already merged from
  the per-`index` deltas; that final chunk's `Reasoning` now carries the
  whole think for the call, the same contract `Content` follows.
- **`provider.WithStreamIdleTimeout(inner, idle)`** — a silence watchdog for
  streams. Every chunk resets the deadline, reasoning deltas included, so a
  long think is not mistaken for a dead connection. Silence before the first
  chunk fails the `ChatStream` call (the shape failover and retry recover
  from); silence after it arrives as one final chunk wrapping the new
  `provider.ErrStreamIdle`, which `DefaultRetryClassifier` reads as
  `Transient`. Either way the upstream context is cancelled. `idle <= 0`
  returns the inner unchanged.
- **Per-call latency on the trace** — `loop.Step.FirstChunkMs` and
  `.LatencyMs` (mirrored on `looper.StepData` and the web timeline), stamped
  on each turn's usage-bearing steps. A provider that answers slowly and one
  that stalls before its first token now look different in a stored run.

### Fixed

- **Reasoning deltas no longer reach the trace writer.** With reasoning
  surfaced, one turn emits thousands of `reasoning_chunk` steps; forwarding
  them filled the writer's queue and the response and tool_call events right
  behind them were dropped under back-pressure. They are filtered at the
  source like streaming chunks — the whole think travels on the response
  step's `Reasoning`.

- **Interleaved thinking survives tool steps.** `Translator.ToNative` now
  replays a stored assistant turn's reasoning when `PassBack` is set —
  `reasoning_details` verbatim and in index order on the OpenRouter wire,
  `reasoning_content` on the other — on *every* assistant message, whether
  or not it called a tool. DeepSeek returns 400 for a thinking-mode request
  whose history drops it; other open models simply start over.
- **Reasoning reaches the persisted trace.** The whole think now rides on
  the turn's usage-bearing steps (`loop.Step.Reasoning`), so it survives
  `stripChunkSteps`, which drops every per-delta `reasoning_chunk` before a
  run is written to disk. Live UIs keep the deltas they always had.
- **`reasoning` and caller `ExtraParams` no longer evict each other.** The
  SDK's `SetExtraFields` replaces the extra-field map rather than merging,
  so the two are now combined before the single call that sets them.
## [v1.9.0] — 2026-09-09

### Added

- Shared request budgets across agents, retries, and auxiliary provider calls.
- `RunResult.NewMessages`, an append journal that survives prompt compaction.

### Fixed

- Token-budget memory now estimates message content and tool payload sizes,
  preserves conversation anchors and complete tool groups, and reports an
  error when a preserved anchor cannot fit the configured budget.
- Memory-manager failures stop `Run` and `Iterator` before the provider,
  preserve their cause and journal, and classify budget exhaustion as
  `usage_exceeded` without retrying.

## [v1.8.1] — 2026-09-08

### Fixed

- **`APIAuto` on the OpenAI provider now routes by endpoint, not by
  effort.** It only chose `/v1/responses` when the request carried a
  reasoning effort, so a provider built with no effort against
  api.openai.com went through `/v1/chat/completions` — which rejects
  function tools for the gpt-5.6 family with a 400 whether or not an
  effort is sent, because the model reasons by default. With `baseURL`
  unset every call now goes through `/v1/responses`; OpenAI-compatible
  endpoints (`WithBaseURL`) keep `/v1/chat/completions`, and an explicit
  `WithAPI` still wins. Callers that worked around this with
  `WithAPI(APIResponses)` can drop it.

## [v1.8.0] — 2026-08-05

Provider-currency release. The Anthropic adapter could not talk to any
current Claude model, its tool schemas were malformed, `Agent.Run`
discarded every provider error, and the cost registry was mispricing
several families in both directions.

> **Upgrade note — `Agent.Run` can now return an error where it used to
> return `(result, nil)`.** It previously swallowed provider failures and
> handed back an empty result with status `"completed"`. Callers that
> ignore the error (`res, _ := agent.Run(...)`) will now dereference a nil
> `res` on a failed call instead of silently reading an empty `Output`.
> Check the error.

### Added — Bedrock support

- **`WithRequestOptions` on the anthropic provider** — passes options
  straight to the underlying SDK client, applied after the provider's own
  so they win on conflict. This is the seam for backends that authenticate
  with something other than an Anthropic API key.
- **`examples/22_aws_bedrock_anthropic`** — Claude Opus 4.8 on Amazon
  Bedrock (SigV4 against the classic `bedrock-runtime.<region>.amazonaws.com`
  endpoint), with a tool call and structured output. Reads
  `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, and `AWS_REGION`.

### Fixed — adapter correctness

- **`Agent.Run` swallowed every provider error.** It delegates to
  `Iterate`, which reports failures as `StepError` steps rather than by
  closing with an error, and `Run` drained the channel purely for side
  effects before returning `nil` unconditionally. A failed call — a 400, a
  timeout, an auth error — came back as a `RunResult` with an empty
  `Output`, `Turns: 0` and status `"completed"`, with the cause discarded.
  This affected **every provider**, not just Anthropic. `Run` now keeps the
  first `StepError` and returns it.

- **Anthropic tool schemas were nested one level too deep, breaking every
  tool call.** `ToolInputSchemaParam` *is* the schema object, but the
  translator assigned the tool's entire JSON Schema to its `Properties`
  field. The wire payload became:

  ```json
  "input_schema": {"type":"object","properties":{
      "$schema":"…","type":"object","additionalProperties":false,
      "properties":{"sku":{…}},"required":["sku"]}}
  ```

  so the model saw a tool whose parameters were named `$schema`, `type`,
  `properties`, `required` and `additionalProperties`, with the real ones
  buried a level down and no top-level `required` at all. Tools were
  effectively uncallable, and for the framework-injected `final_response`
  tool this produced a structured-output close with an empty `output` —
  surfacing as `Decode: empty output (status="completed")`. Properties and
  `required` now map to their own fields; other keywords
  (`additionalProperties`, `$defs`, …) are forwarded via `ExtraFields`;
  `$schema` is dropped.

- **An empty API key no longer sends an empty `x-api-key` header**, which
  would invalidate a SigV4 signature. Providing a key is unchanged.

- **A turn that produced nothing is no longer reported as a successful
  empty run.** With thinking enabled, `max_tokens` covers thinking *and*
  the reply, so an under-budgeted high-effort request can be cut off
  before emitting any text or tool call. The response then carried no
  content and no tool calls, and the loop treats "no tool calls" as a
  final answer — so the run returned `status="completed"` with an empty
  `Output`, and the real cause (`stop_reason`) was discarded by the
  adapter. Those turns now fail with a message naming the stop reason and
  the configured budget. A truncated turn that *did* produce content is
  unaffected: the partial text is still returned.

- **Cloud-platform model ids resolved to `$0`, and Vertex ids were
  overcharged 3x.** Bedrock spells the id `anthropic.<id>`, a cross-region
  inference profile prepends a geo (`us.anthropic.<id>`), and Vertex
  separates the version with `@`. None of those matched a pricing entry,
  so all Bedrock traffic reported as free; worse, `@` was not a family
  boundary, so `claude-opus-4-5@20251101` skipped its own entry and fell
  through to `claude-opus-4` — the Opus 4.0 rate. Both the capability
  lookup and the cost registry now normalise these shapes. An explicitly
  registered platform id still wins, so negotiated rates are preserved.

### Notes — Bedrock

- The Bedrock path additionally requires
  `option.WithoutEnvironmentDefaults()`: the SDK otherwise runs its own
  credential resolution first and fails with "no Anthropic credentials
  found" before the Bedrock middleware signs the request. Both the example
  and the `WithRequestOptions` docs call this out.
- **Current Anthropic models on Bedrock are not invocable with the bare
  model id** on on-demand throughput — they require a cross-region
  inference profile (`us.anthropic.claude-opus-4-8` in a `us-*` region).
  Example 22 derives the geo prefix from `AWS_REGION`.
- The cost registry is keyed by provider, so relabelling with
  `WithProviderID("bedrock")` leaves calls with no pricing table and
  reports `$0` unless rates are registered under that name.

### Fixed (provider currency)

- **Anthropic adapter rejected by every current Claude model.** Two
  independent 400s:
  - The provider only ever emitted extended thinking as
    `{"type":"enabled","budget_tokens":N}`. That shape was **removed** in
    Claude Opus 4.7 and is rejected by Opus 4.7/4.8, Opus 5, Sonnet 5 and
    Fable 5. The provider now selects the wire format from the model id —
    `adaptive` + `output_config.effort` on 4.6+, no thinking field at all
    on Fable 5 / Mythos (which reject even `{"type":"disabled"}`), and the
    legacy budget on 4.5 and older.
  - `Temperature` was written unconditionally by the translator, so any
    call to a model that dropped sampling parameters failed. `temperature`
    / `top_p` / `top_k` are now stripped on models that removed them.

  Both are resolved by longest-prefix match on the model id, so dated
  (`claude-opus-4-7-20260301`), Bedrock (`anthropic.claude-opus-5`) and
  Vertex (`claude-opus-4-5@20251101`) id shapes all resolve correctly. An
  unrecognised id follows the current contract rather than the legacy one.

- **Cost registry overcharged the entire Opus 4.6–4.8 line by 3x.** Opus
  pricing is not flat across the 4.x line: 4.0/4.1 bill at $15/$75 while
  4.5 onward dropped to $5/$25. The bare `claude-opus-4` family key was a
  legal prefix of every later minor, so `claude-opus-4-8` inherited the
  4.0 rate. Silent — the lookup matched, so no missing-entry warning fired.

- **Other mispriced entries**, each verified against the provider's
  published rates: `gpt-5.6-luna` ($1.00/$6.00 → $0.20/$1.20, a 5x
  overcharge), `gpt-5.6-terra` ($2.50/$15.00 → $2.00/$12.00), `o4-mini`
  cached rate, `gemini-2.5-flash` ($0.15/$0.60 → $0.30/$2.50, a ~4x
  *under*charge), `gemini-2.5-pro` cached rate, and `gemini-3.1-pro`
  ($1.25/$10.00 → $2.00/$12.00).

- **`-lite` Gemini tiers inherited their base tier's price.** Same
  prefix-shadowing class as the Opus bug: `gemini-2.5-flash` is a legal
  family prefix of `gemini-2.5-flash-lite`. Each lite tier now has its own
  entry.

### Added — pricing & options

- **Claude 5 family pricing**: `claude-opus-5`, `claude-sonnet-5`,
  `claude-fable-5`, `claude-mythos-5`. These matched no prefix at all and
  were reporting **$0.00** per call.
- Pricing for `claude-opus-4-5/-4-6/-4-7/-4-8`, `gpt-5.5`,
  `gemini-3.6-flash`, and the `-lite` tiers.
- `WithEffort(level)` on the anthropic provider — sets
  `output_config.effort`, including the `xhigh` / `max` levels the
  provider-neutral `ReasoningEffort` enum cannot express. A per-request
  `ReasoningConfig.Effort` still wins; a `BudgetTokens` request is mapped
  onto the effort ladder on models that dropped budgets.
- `WithThinkingCompat` / `WithSamplingParams` — escape hatches to pin the
  wire format for gateways proxying an unrecognised model.
- Adaptive thinking now sets `display: "summarized"` when reasoning is
  surfaced. The API default is `"omitted"` on 4.7+, which streams thinking
  blocks with empty text.
- `TestCostModelPrefixShadowing` locks every family/sibling pricing pair
  that can shadow, so this class of bug fails a test rather than a bill.

### Changed

- **`github.com/openai/openai-go` v1.12.0 → v3.50.0** (two majors; the
  import path is now `/v3`). `ChatCompletionToolParam` and
  `ChatCompletionMessageToolCallParam` became unions to accommodate custom
  tools, the named tool-choice constructor was removed, Responses-API
  `Arguments` widened to a union, and stream `Delta` is now a plain string.
- `github.com/anthropics/anthropic-sdk-go` v1.42.0 → v1.61.0.
- `google.golang.org/genai` v1.56.0 → v1.66.0.
- `github.com/mark3labs/mcp-go` v0.54.0 → v0.57.0.
- Default anthropic model is now `claude-sonnet-5`. The previous default
  (`claude-sonnet-4-20250514`) is deprecated and retires 2026-06-15.

### Notes — pricing

- Retired models still in the registry (`gemini-3-pro`, `gemini-3-flash`,
  `o1`, `o1-mini`, `o3-mini`) are no longer on their vendors' public
  pricing pages. Their rates are marked UNVERIFIED in-code and left in
  place so existing callers keep a non-zero estimate — override with
  `UpdateCost` if you still route to them.
- Sonnet 5's introductory $2/$10 pricing ran through 2026-08-31; the
  registry carries the $3/$15 list rate.

## [v1.7.4] — 2026-07-16

### Added

- **OpenAI Responses API path (`/v1/responses`).** The openai provider can
  now serve calls through the Responses API, unblocking function tools +
  `reasoning_effort` on gpt-5.4 / gpt-5.6 — OpenAI rejects that combination
  on `/v1/chat/completions` with a 400 that points at `/v1/responses`.
  - **Auto-routing.** Per call, the provider picks `/v1/responses` when a
    reasoning effort is resolved for the request AND no custom base URL is
    configured (i.e. the real api.openai.com — OpenAI-compatible endpoints
    often lack `/v1/responses`). Every other request stays on
    chat/completions with a byte-identical wire shape. The new
    `WithAPI(APIResponses | APIChatCompletions)` option pins the surface
    explicitly.
  - **Stateless encrypted-reasoning replay.** Responses-path requests
    always send `store:false` and `include: reasoning.encrypted_content`;
    tool-call replies serialize their reasoning / message / function_call
    output items into an opaque JSON blob on the first
    `ToolCall.Signature` (marker key `looper_openai_responses`) and replay
    it verbatim on the next turn of the tool loop — the Responses-API
    analogue of Gemini's thoughtSignature round-trip. Foreign or missing
    signatures fall back to plain function_call synthesis, so histories
    recorded by the chat path (or other providers) keep working.
  - **Streaming with the same contracts as the chat path.** Synchronous
    first-event probe (pre-content HTTP failures surface as the function
    return error, so Failover/Retry wrappers engage instead of staying
    committed to a broken inner), per-chunk provenance stamping, and a
    cumulative final chunk with mapped usage — failed/incomplete streams
    still bill the usage they carried.

## [v1.7.1] — 2026-07-10

### Fixed

- **Embedded panels never received live SSE events.** The SSE writer's
  trailing write-deadline reset treated `http.ErrNotSupported` as fatal, so
  any `http.ResponseWriter` without deadline support (e.g. an embedded panel
  bridging the stream through a non-net/http transport) had its stream
  closed right after the `: connected` prelude — the SPA fell into a silent
  reconnect loop and live updates never arrived. Deadline-less writers are
  now tolerated end to end, matching the tolerance the write/flush calls
  already had.

## [v1.7.0] — 2026-07-10

The supervision panel becomes embeddable: a public `analytics` package mounts
the whole panel inside a host Go binary, with in-process trace delivery — the
monolith-friendly alternative to a `looper serve` sidecar.

### Added

- **`analytics` package — embedded panel.** `analytics.New(ctx, Config)`
  composes the CLI's own building blocks (web server, store connectors, trace
  pipeline) into a value that is both a plain `http.Handler` (SPA +
  `/api/state/*` + `/api/events` SSE + `/ingest`) and a `looper.TraceSink`.
  Config selects the store connector (`PostgresDSN` with embedded migrations,
  `StoreDir` JSON folder, or in-memory), the public `BasePath`, and an
  optional `IngestToken` guarding only the HTTP `/ingest` route. The embedded
  panel ships **without** its own login gate by design: the host's
  authentication/permission middleware wraps the route, and `GET /api/me`
  reports an open panel so the SPA skips its login screen.
- **`looper.TraceSink` + `looper.WithTraceSink`.** The tracing transport is
  now a port: the default adapter still POSTs to `LOOPER_TRACE_ENDPOINT`,
  while `WithTraceSink` routes an agent's events to an in-process sink with
  identical queue/backpressure semantics (async worker, silent drops on
  overflow, inline delivery for `run_start`/`run_end`). Sub-agent parent
  linkage via context is unchanged.
- **Base-path-aware SPA.** `internal/web.WithBasePath` injects the mount
  point into `index.html` (`window.__LOOPER_BASE__` + `<base>` tag); the
  bundle now builds with relative asset URLs and derives router base, API
  calls, SSE stream, and login redirects from the injected value. Served at
  root, behavior is byte-for-byte what it was.
- New example `21_embedded_analytics` (host app + in-house middleware +
  in-process tracing).

### Changed

- `internal/web.Server` gained `IngestEvent(TraceEvent) error` — the
  transport-agnostic core behind `POST /ingest`; the HTTP handler is now a
  thin decoder over it.
- **gpt-5.6 pricing.** Official rates for `gpt-5.6-sol` / `gpt-5.6-terra` /
  `gpt-5.6-luna` (July 2026). Previously these ids family-matched the gpt-5
  entry — a 4× underestimate for Sol. Cache reads keep the 90% discount;
  cache writes bill at the existing 1.25×-input fallback, which matches the
  published rates exactly.

## [v1.6.2] — 2026-07-10

### Security

- Bumped indirect dependency `golang.org/x/crypto` to v0.52.0, clearing the
  remaining 13 Dependabot alerts (all advisories against `x/crypto < 0.52.0`;
  7 critical / 2 high / 4 moderate).

## [v1.6.1] — 2026-07-10

### Security

- Bumped indirect dependency `golang.org/x/net` to v0.55.0
  ([Dependabot alert](https://github.com/cuatroochenta-idi/looper-agent/security/dependabot/2):
  moderate DoS in the HTML parser affected `< 0.55.0`).

## [v1.6.0] — 2026-07-10

The supervision panel grows up: a JSON REST + typed SSE API behind an embedded
SolidJS SPA, an optional PostgreSQL backend, a production login gate, and a
config file — plus a cost-tracking pass that prefers real API-reported prices.

### Added

- **Subagent-aware JSON API + typed SSE.** New `/api/state/*` REST surface
  (`summary`, `runs`, `runs/{id}`, `chats`, `costs`) and a single multiplexed
  `GET /api/events` SSE stream (topics: `runs`, `chats`, `run:{id}`, `summary`),
  replacing the old htmx-fragment endpoints and per-view SSE streams. Runs are a
  flat list with parent linkage; `kind` (`run`|`subagent`) is derived
  server-side; costs roll up as self vs subtree.
- **SolidJS UI embedded in the binary.** The panel is now a Bun+Vite SolidJS SPA
  embedded via `//go:embed` (`internal/web/ui/dist`). The built bundle is
  committed at release time, so `go install` / module consumers get the real UI
  with no JS toolchain; `make ui-build` regenerates it (Bun) and `make ui-dev`
  runs the Vite dev server (proxying `/api`, `/ingest`, `/sse` to `:9090`).
- **PostgreSQL backend with versioned Atlas migrations.** `--db` / `LOOPER_DB`
  selects a Postgres store (overrides the folder `--store`); migrations are
  authored via Atlas (`make db-diff`, `internal/store/postgres/migrations`).
- **Auth for production.** Optional login gate (`auth.password`) with an HMAC
  `looper_session` cookie and a bearer-token-protected `/ingest`; the effective
  ingest token is logged at boot so external agents can be wired via
  `LOOPER_INGEST_TOKEN`. `POST /api/login`, `POST /api/logout`, `GET /api/me`.
- **Config file.** Optional `looper.json` (`port`, `db`, `store_dir`, `auth`,
  `model_costs`) with `LOOPER_*` env overrides and `flags > env > file >
  defaults` precedence; new `--config` flag. Unknown fields are a hard error.
- **Custom cost dictionary.** `looper.json` `model_costs` and
  `telemetry.CostModel.WithCustomCosts` override the built-in price matrix during
  estimation.
- New example `20_server_panel` demonstrating the production supervision-server
  pattern (login gate, ingest token, custom pricing, folder-or-postgres store).

### Changed

- **Cost precision cascade.** The API-reported cost is now preferred per call —
  including for failed/partial calls, whose partial usage is still attributed —
  falling back to pricing-table estimation only when no API cost is reported.
  Custom pricing (dict) outranks the built-in matrix during estimation.
  Cache-write tokens are now priced as their own bucket (alongside cache reads),
  and `cost_estimated` / `CostBreakdown.Estimated` marks any figure that
  involved estimation.
- **`provider.Usage` normalisation contract** (breaking for adapter authors):
  `InputTokens` is the inclusive prompt total; `CachedTokens` (cache reads) and
  the new `CacheWriteTokens` (cache writes) are subsets of it. The Anthropic
  adapter now sums its disjoint buckets accordingly. `Usage`/`CostBreakdown`
  across `provider`, `loop`, `looper`, and `telemetry` gained
  `CacheWriteTokens` / `CacheWriteUSD` / `Estimated` fields.
- Aggregate panel figures (`/api/state/summary`, `/api/state/costs`, chat
  cards) count each run's **self** cost exactly once — sub-agent spend no
  longer double-counts or pollutes the tracker, and sub-agent runs never
  produce their own chat messages when their parent is known.
- Streaming chunks are now transient end to end: forwarded live over the
  `chunk` SSE event to `run:{id}` subscribers only, and stripped from the
  in-memory record at run end (previously they accumulated in RAM for runs
  nobody was viewing).

### Fixed

- **Anthropic streaming billed $0.** The streaming path never read usage from
  `message_start` / `message_delta`, so every streamed Claude call reported
  zero tokens and zero cost. It also swallowed stream errors entirely —
  a mid-stream failure surfaced as a successful, quietly truncated turn.
- Mid-stream failures now bill the partial usage the API already charged
  (all three providers attach usage to error chunks; the loop records it
  before emitting `StepError`).
- Anthropic `cache_creation_input_tokens` (billed at 1.25× input) were
  silently dropped; Gemini `thoughts_token_count` (billed as output) was
  never counted.
- `looper serve`'s in-process runner recomputed run cost from aggregate
  tokens, discarding the per-provider attribution and any API-reported cost
  the run already carried.

### Removed

- The templ/datastar server-rendered UI: all `*.templ` components, the
  htmx-fragment `/partials/*` routes, and the per-view `/sse/*` streams.
  Panel consumers migrate to `/api/state/*` + `/api/events` (see
  `docs/tasks/2026-07-10_api_contract.md`). The `templ` CLI is no longer a
  dev dependency.

## [v1.5.1] — 2026-06-26

### Fixed

- A `final_response` tool call is always recognised as the structured-output
  close, even when the model omits the `output` wrapper — it no longer falls
  through to "unknown tool" execution.

## [v1.5.0] — 2026-06-26

### Fixed

- Double-encoded structured output (a JSON string containing JSON) is
  normalised before schema validation.

## [v1.4.0] — 2026-06-26

### Changed

- Native provider `response_format` is used only for tool-less agents;
  agents with tools keep the injected `final_response` tool so tool use and
  structured output compose.

## [v1.3.0] — 2026-06-26

### Changed

- Structured-output closes are gated through the `TurnValidator`: a rejected
  close answers the dangling tool call in-band (keeping history
  provider-valid) instead of committing the run.

## [v1.2.2] — 2026-06-26

Temperature is now opt-in. Previously every request carried `temperature: 0.7`
(the openai Translator baked the provider default unconditionally), which made
reasoning models — gpt-5.x, o-series — fail with a 400 (`temperature does not
support 0.7 … only the default (1) is supported`). Now temperature is omitted
unless explicitly configured, so the provider's own default applies and
reasoning models work out of the box.

### Changed

- `provider/openai` only sets `temperature` on a request when one is
  configured (non-zero). The Translator no longer bakes the provider default
  into every request.
- Default temperature dropped from `0.7` to unset (`0`) in the openai provider,
  the loop, and the agent. Set a value explicitly via `WithTemperature` /
  `WithLoopTemperature` (or per-request `LLMRequest.Temperature`) to send it.
  anthropic and google already gated temperature behind a non-zero check, so
  they only change by no longer receiving the loop's `0.7` default.

### Note

A temperature of exactly `0` is treated as "unset" (omitted). Callers that
relied on the implicit `0.7` should set it explicitly.

## [v1.2.1] — 2026-06-26

API-reported cost. When an upstream gateway returns the actual price of a call
(OpenRouter's `usage.cost`), the telemetry now uses it as the authoritative
total instead of estimating from the hardcoded price matrix; the matrix becomes
the fallback for providers that don't report a cost. Additive — the only
surface change is a new `Cost` field on `provider.Usage` and `telemetry.Usage`.

### Added

- `provider.Usage.Cost` / `telemetry.Usage.Cost` (USD) — the cost reported by
  the upstream API for a call, zero when none is reported. Multi-provider
  chains propagate the inner's value; the run accumulator sums it per
  (provider, model).
- `provider/openai` now reads a top-level `cost` field from the usage RawJSON
  on both the streaming and non-streaming paths (OpenRouter and compatible
  gateways), populating `Usage.Cost`.

### Changed

- `telemetry.CostModel.Calculate`: when `Usage.Cost > 0` it is authoritative
  for `TotalUSD`; the input/output/cached split is re-scaled from the matrix
  ratio so the breakdown stays consistent, degrading to zero on a matrix miss.
  When `Usage.Cost == 0` the behaviour is unchanged (matrix only). The
  cost-miss warning is now suppressed when an API cost is present.

## [v1.2.0] — 2026-06-25

Lazy skills: a skill can now be loaded on demand by the model instead of always
sitting in the system prompt, keeping the base context small. Minor and
additive in practice — the only contract change is two new methods on the
`skill.Skill` interface, and every in-repo implementer was updated.

### Added

- Unified skill content API: `skill.Skill` now also requires `Title() string`
  and `Summary() string` alongside the existing `Name()`, `RegisterTools()`,
  and `PromptFragment()`. Every skill — eager or lazy — exposes the same API;
  `Title`/`Summary` feed the compact skills index, `PromptFragment` carries the
  full instructions.
- `skill.LazySkill` — a `Skill` plus an unembeddable marker. Embed the new
  `skill.Lazy` struct into a skill to make it load-on-demand. Until the model
  loads it, only its `Title` + `Summary` appear in a `## Skills (load on demand
  …)` index in the system prompt; its tools stay hidden and its full
  `PromptFragment` is withheld.
- Auto-injected `load_skill` tool. When an agent is built with one or more lazy
  skills, `NewAgent` registers a native `load_skill` tool. Calling it with a
  skill name validates against the lazy set (erroring with the list of valid
  names on a miss) and returns that skill's full `PromptFragment` plus the list
  of unlocked tools, delivered as a tool result into history (never the base
  prompt).
- Activation gating read from history. A `DynamicToolsFunc` exposes the base
  tools (eager + standalone + `load_skill`) on every turn and turns a lazy
  skill's tools on once a `load_skill` call for it appears in the conversation.
  Detection is structural (assistant tool-calls, not text markers), order is
  preserved for prompt-cache stability, and a user-supplied `WithDynamicTools`
  takes precedence. Lazy-skill tools are also registered in the main registry,
  so a stray call before loading degrades gracefully rather than erroring.

### Changed

- Existing skill implementers were updated to the unified API (e.g. example
  `06_skill_and_toolkit`'s `TranslatorSkill` gained `Title`/`Summary`). New
  example `19_lazy_skills` demonstrates an eager skill alongside a lazy one.

## [v1.1.1] — 2026-06-25

Streaming robustness for OpenAI-compatible servers that append non-standard SSE
telemetry. No API changes.

### Fixed

- `provider/openai` `ChatStream` no longer fails a turn when the upstream sends
  SSE *comment* frames (e.g. `: energy …`, `: cost …`) after the usage chunk —
  as NeuralWatt / vLLM do. openai-go decodes each comment as an empty-data event
  and `json.Unmarshal("")` returns a `*json.SyntaxError` ("unexpected end of
  JSON input"); previously that surfaced as a spurious `network_error` and
  killed the turn despite a fully-streamed reply. The drop is narrow and typed:
  only a `*json.SyntaxError` that arrives *after* a `finish_reason` (reply
  already complete) is ignored. Server `error` events, connection drops, and
  any malformed chunk before `finish_reason` (a real truncation) still
  propagate.

## [v1.1.0] — 2026-06-22

Debug panel: sub-agents are now presented consistently as nested work, and the
chat trace no longer fights the operator's scroll. No API changes.

### Added

- Sub-agent indicator badge (`⤷ N sub-agents · M live`) on the parent run's
  card across all three list surfaces — dashboard "Recent runs", the chats
  conversation list, and the traces sidebar — so delegated work is visible at a
  glance without opening the run.

### Changed

- Sub-agent runs are no longer listed as standalone entries in the chat thread,
  the chats conversation list, or the dashboard "Recent runs" feed. They nest
  under their parent (whose trace still expands them inline) and are summarized
  by the new badge. Conversation grouping now keys a run by its **root
  ancestor**, so a session-less parent and the sub-agents it spawns stay a
  single conversation instead of splitting into an empty "ghost".
- Removed the read-only "Trigger a run" explainer panel from the dashboard and
  trimmed the "trigger via `POST /api/run`" hints from the empty states.

### Fixed

- **Chat trace no longer jumps to the top on live updates.** The scroll
  container now carries a stable per-run id, so datastar morphs it in place
  across SSE patches instead of replacing the node (which reset `scrollTop` to
  0 under rapid event bursts). Switching to a different run still resets to the
  top, as expected.
- **A stale trace stream can no longer hijack the panel.** Selecting one chat
  bubble then another used to leave the first run's SSE stream alive; on its
  next tick it patched the shared panel back to the old run (and, with the
  per-run id, reset scroll). A single `$selected`-keyed subscription now owns
  the trace panel, so the previous run's stream is cancelled on switch.
- Conversation-card cost and sub-agent counts now derive from the same
  full-store rollup as the in-thread bubbles, so the card and the bubbles always
  agree — previously they could diverge under an active time/status filter.

## [v1.0.0] — 2026-06-09

First stable release. The public API surface (`looper`, `loop`, `provider`,
`tool`, `toolkit`, `skill`, `mcp`, `memory`, `message`, `pause`, `telemetry`)
is now covered by the semver compatibility promise: no breaking changes
without a major version bump.

### Fixed

- **Debug panel no longer hangs.** Three compounding defects eliminated:
  - SSE patches now set a 15 s per-write deadline via
    `http.ResponseController`. Previously a half-dead client (laptop sleep,
    dropped network without RST) blocked the stream write forever once the
    kernel buffer filled — leaking the goroutine and pinning one of the
    browser's six per-host connections until the tab starved.
  - `Store.Find`/`Store.All` now return snapshot clones instead of live
    shared pointers, removing a data race between SSE renders reading
    `run.Steps` and the ingest path appending to it.
  - The HTTP server now sets `ReadHeaderTimeout`/`ReadTimeout`/`IdleTimeout`
    (no `WriteTimeout` — SSE writes are bounded individually), and the
    stuck-run sweeper publishes UI notifications before disk persistence.
- SSE patch failures are now logged unless the client already disconnected.
- Package doc example for `looper` updated to the real constructor API.

### Highlights accumulated since the last published release (v0.2.0)

- `FailoverProvider` + `KeyRotationProvider` for native provider chaining,
  with geometric backoff and typed errors (`ErrAllProvidersFailed`,
  `ErrAllKeysFailed`, `ErrCircuitOpen`). (v0.4.x)
- Per-provider cost tracking, per-chunk provenance (provider/model/key
  suffix on every step), and fallback-call accounting. (v0.4.x)
- OpenAI streaming probes the first chunk so pre-content errors surface for
  failover instead of dying mid-stream. (v0.4.0)
- Debug panel: chats view, inline sub-agent traces, model-per-step, cost
  rollup, run-tree-scoped stuck-run sweeper, "unknown" terminal status,
  live per-model token breakdown. (v0.3.x–v0.4.x)
- `SetFinalResponse` for canonical halt-turn wrap-up text.
- Parallel tool execution: tools with `ToolConfig.Parallel = true` run
  concurrently within a turn; sequential tools run afterwards in order.

[v1.1.0]: https://github.com/cuatroochenta-idi/looper-agent/releases/tag/v1.1.0
[v1.0.0]: https://github.com/cuatroochenta-idi/looper-agent/releases/tag/v1.0.0
