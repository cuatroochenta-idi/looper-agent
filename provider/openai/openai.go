// Package openai implements the OpenAI LLMProvider using the official
// openai-go SDK (github.com/openai/openai-go).
//
// The translator converts universal messages to OpenAI's chat completion
// format. The system prompt is injected as the first message in each request,
// not stored in History.
package openai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cuatroochenta-idi/looper-agent/message"
	"github.com/cuatroochenta-idi/looper-agent/provider"
	"github.com/cuatroochenta-idi/looper-agent/tool"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/shared"
)

// Provider implements provider.LLMProvider for OpenAI.
type Provider struct {
	model string
	// client is a value type, not a pointer (openai.NewClient returns Client).
	client openai.Client
	// requestOptions are extra SDK client options, applied after the
	// provider's own (API key, base URL) so they win on conflict. See
	// WithRequestOptions.
	requestOptions []option.RequestOption
	config         *provider.CacheConfig
	translator     *Translator
	maxTokens      int
	temperature    float64

	// providerID is the label stamped on every LLMResponse / StreamChunk
	// so the trace UI and cost tables can attribute the call. Defaults to
	// "openai"; override with WithProviderID when this provider points at
	// an OpenAI-compatible endpoint (LM Studio, OpenRouter, Ollama, vLLM)
	// and the user wants to distinguish those backends in telemetry.
	providerID string

	// apiKeys holds multiple keys for rotation.
	apiKeys  []string
	keyIndex int

	// baseURL points at an OpenAI-compatible endpoint (LM Studio, OpenRouter,
	// Ollama, vLLM…). Empty means the SDK default — api.openai.com.
	baseURL string

	// reasoningEffort is the default reasoning_effort for o-series / gpt-5.
	// Per-request ReasoningConfig overrides this.
	reasoningEffort shared.ReasoningEffort
	// includeReasoning is the default for "surface reasoning deltas in
	// StreamChunk.Reasoning". Per-request overrides win.
	includeReasoning bool

	// openModel configures thinking for an open-weights model behind an
	// OpenAI-compatible endpoint. Nil (the default) leaves every wire byte
	// exactly as it was; see open_model.go for the precedence rules
	// against reasoningEffort / includeReasoning.
	openModel *OpenModelReasoning

	// api selects which OpenAI API surface serves this provider's calls.
	// The zero value (APIAuto) routes per call — see apiFor in responses.go.
	api API
}

// API selects the OpenAI API surface a request goes through.
type API string

const (
	// APIAuto (the default) picks per call: /v1/responses when the provider
	// points at the real api.openai.com (baseURL unset); /v1/chat/completions
	// otherwise. OpenAI rejects function tools on chat/completions for the
	// gpt-5.6 family with a 400 that says to use /v1/responses — and it does
	// so whether or not the request names a reasoning effort, because the
	// model reasons by default. Routing by endpoint follows that guidance
	// without breaking OpenAI-compatible endpoints, which usually lack
	// /v1/responses.
	APIAuto API = ""

	// APIChatCompletions forces the legacy /v1/chat/completions path.
	APIChatCompletions API = "chat_completions"

	// APIResponses forces the /v1/responses path.
	APIResponses API = "responses"
)

// Option configures an OpenAI Provider.
type Option func(*Provider)

// WithModel sets the model name (default: "gpt-4o").
func WithModel(model string) Option {
	return func(p *Provider) { p.model = model }
}

// WithCacheStrategy sets the cache behavior.
func WithCacheStrategy(strategy provider.CacheStrategy) Option {
	return func(p *Provider) { p.config.Strategy = strategy }
}

// WithCacheMinTokens sets the minimum tokens to trigger caching.
func WithCacheMinTokens(n int) Option {
	return func(p *Provider) { p.config.MinTokens = n }
}

// WithMaxTokens sets the default max completion tokens.
func WithMaxTokens(n int) Option {
	return func(p *Provider) { p.maxTokens = n }
}

// WithTemperature sets the default temperature.
func WithTemperature(t float64) Option {
	return func(p *Provider) { p.temperature = t }
}

// WithBaseURL sets a custom base URL (for OpenRouter, Ollama, LM Studio, vLLM…).
// The client is built once in NewProvider after every option has run, so this
// just stores the URL — earlier we built the client here and the default
// constructor at the end of NewProvider clobbered it.
func WithBaseURL(url string) Option {
	return func(p *Provider) { p.baseURL = url }
}

// WithRequestOptions passes extra options straight to the underlying SDK
// client. They are applied after the provider's own (API key, base URL),
// so they win on conflict. Use it to supply an http.Client — for example
// one whose transport logs every HTTP attempt, which is the only way to
// see the retries the SDK performs on its own (connection errors, 408,
// 409, 429 and 5xx are retried twice with no log line) — or to change the
// SDK's retry budget with option.WithMaxRetries.
func WithRequestOptions(opts ...option.RequestOption) Option {
	return func(p *Provider) { p.requestOptions = append(p.requestOptions, opts...) }
}

// WithAPIKeys sets multiple API keys for round-robin rotation.
func WithAPIKeys(keys ...string) Option {
	return func(p *Provider) {
		p.apiKeys = keys
	}
}

// WithReasoningEffort sets the default effort for reasoning models.
func WithReasoningEffort(e provider.ReasoningEffort) Option {
	return func(p *Provider) { p.reasoningEffort = toSDKEffort(e) }
}

// WithAPI pins the API surface (chat completions vs responses) instead of
// the per-call APIAuto routing. Use APIResponses to force the responses
// path (e.g. against a fake server in tests, or when effort comes per
// request), APIChatCompletions to keep reasoning models on the legacy path.
func WithAPI(api API) Option {
	return func(p *Provider) { p.api = api }
}

// WithIncludeReasoning controls whether reasoning_content deltas from
// LM Studio / DeepSeek-R1 / Qwen3 / etc. (and any future first-party
// surface) are emitted on StreamChunk.Reasoning. When false (default)
// reasoning is discarded so the loop sees only the model's final text.
func WithIncludeReasoning(b bool) Option {
	return func(p *Provider) { p.includeReasoning = b }
}

// WithProviderID overrides the provider-id label stamped on every response
// and chunk. The default is "openai". Set this to distinguish backends
// when the provider points at an OpenAI-compatible endpoint (e.g.
// "openrouter", "lmstudio", "ollama", "vllm") so the trace UI and cost
// tables don't collapse them into one bucket.
func WithProviderID(id string) Option {
	return func(p *Provider) {
		if id != "" {
			p.providerID = id
		}
	}
}

func toSDKEffort(e provider.ReasoningEffort) shared.ReasoningEffort {
	switch e {
	case provider.ReasoningEffortDisabled, provider.ReasoningEffortMinimal,
		provider.ReasoningEffortLow, provider.ReasoningEffortMedium,
		provider.ReasoningEffortHigh, provider.ReasoningEffortXHigh, provider.ReasoningEffortMax:
		return shared.ReasoningEffort(e)
	default:
		return ""
	}
}

func supportsTemperature(model string, effort shared.ReasoningEffort) bool {
	switch {
	case strings.HasPrefix(model, "gpt-6.2-"):
		return false
	case strings.HasPrefix(model, "gpt-6-"), strings.HasPrefix(model, "gpt-6.1-"):
		return effort == shared.ReasoningEffortNone
	default:
		return true
	}
}

// NewProvider creates an OpenAI provider with the given API key.
func NewProvider(apiKey string, opts ...Option) *Provider {
	cfg := provider.DefaultCacheConfig()
	p := &Provider{
		model:      "gpt-4o",
		providerID: "openai",
		config:     &cfg,
		// No explicit cap by default. applyMaxTokens skips the param
		// entirely when n <= 0, so OpenAI's per-model completion
		// ceiling applies (e.g. 128k for gpt-5-mini). Callers that
		// need a smaller budget use WithMaxTokens. The previous 4096
		// default silently truncated tool_call arguments on reasoning
		// families; a 200k default was rejected by gpt-5-mini's actual
		// 128k cap — neither extreme is right, so the framework now
		// stays out of the way.
		maxTokens:   0,
		temperature: 0,
	}

	for _, opt := range opts {
		opt(p)
	}

	if len(p.apiKeys) == 0 {
		p.apiKeys = []string{apiKey}
	}

	clientOpts := []option.RequestOption{option.WithAPIKey(p.apiKeys[0])}
	if p.baseURL != "" {
		clientOpts = append(clientOpts, option.WithBaseURL(p.baseURL))
	}
	clientOpts = append(clientOpts, p.requestOptions...)
	p.client = openai.NewClient(clientOpts...)

	p.translator = &Translator{
		model:       p.model,
		maxTokens:   p.maxTokens,
		temperature: p.temperature,
		openModel:   p.openModel,
	}
	return p
}

// Model returns the configured model name.
func (p *Provider) Model() string { return p.model }

// Chat sends a non-streaming chat completion request.
func (p *Provider) Chat(ctx context.Context, req provider.LLMRequest) (*provider.LLMResponse, error) {
	// Route to /v1/responses when the resolved config calls for it (see
	// apiFor). The chat/completions path below stays byte-identical for
	// every request that doesn't.
	if p.apiFor() == APIResponses {
		return p.chatResponses(ctx, req)
	}

	params := p.translator.ToNative(req.SystemPrompt, req.Messages, req.Tools).(openai.ChatCompletionNewParams)

	// Resolve the effective model BEFORE applying request-level config:
	// applyMaxTokens routes by model family (o-series / gpt-5 need
	// max_completion_tokens; legacy chat models keep max_tokens), so it
	// must see the final model name, not the translator's default.
	model := req.Model
	if model == "" {
		model = p.model
	}
	params.Model = shared.ChatModel(model)

	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = p.maxTokens
	}
	applyMaxTokens(&params, model, maxTokens)

	if req.Temperature != 0 {
		params.Temperature = openai.Float(req.Temperature)
	}
	if tc := buildToolChoiceParams(req.ToolChoice); tc != nil && len(req.Tools) > 0 {
		params.ToolChoice = *tc
	}
	if rf, err := buildResponseFormatParams(req.ResponseSchema, req.ResponseSchemaName, req.ResponseFormatMode); err != nil {
		return nil, fmt.Errorf("openai response_format: %w", err)
	} else if rf != nil {
		params.ResponseFormat = *rf
	}
	p.applyReasoningAndExtras(&params, req)

	chat, err := p.client.Chat.Completions.New(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("openai chat: %w", err)
	}

	resp, err := p.translator.FromNative(chat)
	if err != nil {
		return nil, fmt.Errorf("openai translate response: %w", err)
	}
	// reasoning_content is non-standard but emitted by LM Studio / DeepSeek /
	// Qwen3 — peek into the raw JSON of the first choice's message.
	if len(chat.Choices) > 0 && (p.shouldIncludeReasoning(req.Reasoning) || p.openModel.captures()) {
		raw := chat.Choices[0].Message.RawJSON()
		if r := extractReasoningField(raw); r != "" {
			resp.Reasoning = r
		}
		if p.openModel.captures() {
			resp.ReasoningDetails = extractReasoningDetails(raw)
		}
	}
	resp.ProviderID = p.providerID
	resp.ModelID = model
	resp.APIKeySuffix = provider.APIKeySuffix(p.apiKeys[0])
	return resp, nil
}

// resolveEffort picks the effort to send: per-request if set, else the
// provider default. Returns "" to omit the field entirely.
func (p *Provider) resolveEffort(rc *provider.ReasoningConfig) shared.ReasoningEffort {
	if rc != nil && rc.Effort != provider.ReasoningEffortNone {
		return toSDKEffort(rc.Effort)
	}
	return p.reasoningEffort
}

// shouldIncludeReasoning is true when the caller (per-request or provider
// default) asked for reasoning traces in the output. OpenModelReasoning.Trace
// only ever turns surfacing on, so leaving it false keeps the older knobs in
// charge.
func (p *Provider) shouldIncludeReasoning(rc *provider.ReasoningConfig) bool {
	if p.openModel != nil && p.openModel.Trace {
		return true
	}
	if rc != nil {
		return rc.IncludeInOutput
	}
	return p.includeReasoning
}

// applyReasoningAndExtras sets the thinking knobs and the caller's
// ExtraParams on a chat-completions request. Both go through a single
// SetExtraFields call because that setter REPLACES the extra-field map
// rather than merging into it — two calls would silently drop the first.
//
// On the OpenRouter wire the effort travels inside the `reasoning` object
// and the legacy top-level `reasoning_effort` is suppressed, so the request
// can never name two different efforts.
func (p *Provider) applyReasoningAndExtras(params *openai.ChatCompletionNewParams, req provider.LLMRequest) {
	fallbackEffort := string(p.resolveEffort(req.Reasoning))

	extra := make(map[string]any, len(req.ExtraParams)+1)
	for k, v := range req.ExtraParams {
		extra[k] = v
	}

	if p.openModel.usesOpenRouterWire() {
		if obj := p.openModel.reasoningObject(fallbackEffort); obj != nil {
			extra["reasoning"] = obj
		}
	} else if eff := p.openModel.effectiveEffort(fallbackEffort); eff != "" {
		params.ReasoningEffort = shared.ReasoningEffort(eff)
	}

	if !supportsTemperature(string(params.Model), params.ReasoningEffort) {
		params.Temperature = param.Opt[float64]{}
	}

	if len(extra) > 0 {
		params.SetExtraFields(extra)
	}
}

// ChatStream sends a streaming chat completion request.
func (p *Provider) ChatStream(ctx context.Context, req provider.LLMRequest) (<-chan provider.StreamChunk, error) {
	// Same routing rule as Chat — see apiFor in responses.go.
	if p.apiFor() == APIResponses {
		return p.chatStreamResponses(ctx, req)
	}

	params := p.translator.ToNative(req.SystemPrompt, req.Messages, req.Tools).(openai.ChatCompletionNewParams)

	model := req.Model
	if model == "" {
		model = p.model
	}
	params.Model = shared.ChatModel(model)

	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = p.maxTokens
	}
	applyMaxTokens(&params, model, maxTokens)

	if req.Temperature != 0 {
		params.Temperature = openai.Float(req.Temperature)
	}
	if tc := buildToolChoiceParams(req.ToolChoice); tc != nil && len(req.Tools) > 0 {
		params.ToolChoice = *tc
	}
	if rf, err := buildResponseFormatParams(req.ResponseSchema, req.ResponseSchemaName, req.ResponseFormatMode); err != nil {
		return nil, fmt.Errorf("openai response_format: %w", err)
	} else if rf != nil {
		params.ResponseFormat = *rf
	}
	p.applyReasoningAndExtras(&params, req)
	// Request token usage in the streaming response — OpenAI omits it by default.
	params.StreamOptions = openai.ChatCompletionStreamOptionsParam{
		IncludeUsage: openai.Bool(true),
	}

	includeReasoning := p.shouldIncludeReasoning(req.Reasoning)
	// The harmony filter has to keep parsing markers even when nobody wants
	// the reasoning strand, so it gets the union of both gates: capture is
	// for the history / echo-back, includeReasoning for the live deltas.
	captureReasoning := p.openModel.captures()
	harmony := newHarmonyFilter(includeReasoning || captureReasoning)
	stream := p.client.Chat.Completions.NewStreaming(ctx, params)

	// Synchronous first-chunk probe. NewStreaming issues the HTTP request
	// (retries included) and returns at the response headers, but the
	// SSE body is read lazily by stream.Next(), so without this probe a
	// pre-content failure (e.g. OpenRouter "No endpoints found for X"
	// 404, auth 401, malformed request 400) gets buried in the
	// final-chunk's Error field after we've already returned
	// (channel, nil) to the caller. Both FailoverProvider.ChatStream
	// (failover.go) and RetryProvider.ChatStream (retry.go) gate their
	// recovery on the function-return error and therefore stay
	// committed to the broken inner — exactly the silent-failover bug
	// this probe prevents. Probing here moves no latency: the framework
	// loop blocks on the first chunk anyway, so the wait shifts but
	// the total time is unchanged. Cancellation also wins here because
	// stream.Next() respects ctx.
	var pendingChunk *openai.ChatCompletionChunk
	if stream.Next() {
		c := stream.Current()
		pendingChunk = &c
	} else if err := stream.Err(); err != nil {
		return nil, fmt.Errorf("openai stream: %w", err)
	}

	ch := make(chan provider.StreamChunk, 64)
	// Precomputed once per stream — every chunk emission stamps it so the
	// trace UI can render per-chunk attribution without re-deriving the
	// key surface on every delta.
	keySuffix := provider.APIKeySuffix(p.apiKeys[0])

	go func() {
		defer close(ch)
		var toolCallMap map[int]*toolCallAccumulator
		var contentBuilder string
		// With stream_options.include_usage=true, OpenAI emits an extra chunk
		// after finish_reason whose Choices slice is empty and whose Usage
		// is populated. We must drain the stream until completion to capture
		// it, rather than returning at finish_reason.
		var finalChunk *openai.ChatCompletionChunk

		// sawFinish records whether the model signalled completion via a
		// finish_reason. Once set, the model's reply is whole; any error that
		// surfaces afterwards is post-completion noise (see the stream.Err()
		// handling below) rather than a truncated response.
		var sawFinish bool

		// Thinking accumulators, filled only when the open-model config
		// asked for capture. The text mirrors contentBuilder (the whole
		// think for the call) and the merger reassembles the structured
		// entries the endpoint split across deltas; both ride out on the
		// final chunk.
		var reasoningBuilder strings.Builder
		var details detailsMerger

		// Per-chunk handler. Factored out as a closure so the probed first
		// chunk (above) and the rest of the stream go through the exact
		// same branches — no risk of the two paths drifting.
		handleChunk := func(chunk openai.ChatCompletionChunk) {
			if len(chunk.Choices) > 0 {
				delta := chunk.Choices[0].Delta

				// reasoning_content is a non-standard delta field used by
				// LM Studio, DeepSeek-R1, Qwen3, etc. We read it off the
				// raw JSON since the SDK schema doesn't expose it.
				rawDelta := delta.RawJSON()
				if r := extractReasoningField(rawDelta); r != "" {
					if captureReasoning {
						reasoningBuilder.WriteString(r)
					}
					if includeReasoning {
						ch <- provider.StreamChunk{Reasoning: r, ProviderID: p.providerID, ModelID: model, APIKeySuffix: keySuffix}
					}
					// Either way: skip the content-arm — many local
					// models repeat the same text in both fields.
				}
				if captureReasoning {
					details.feed(rawDelta)
				}

				// Text content delta — pipe through the Harmony filter,
				// which routes <|channel|>analysis fragments to reasoning
				// and surfaces only the final-channel text as content.
				if delta.Content != "" {
					cText, rText := harmony.feed(delta.Content)
					if cText != "" {
						contentBuilder += cText
						ch <- provider.StreamChunk{Content: cText, ProviderID: p.providerID, ModelID: model, APIKeySuffix: keySuffix}
					}
					if rText != "" {
						if captureReasoning {
							reasoningBuilder.WriteString(rText)
						}
						if includeReasoning {
							ch <- provider.StreamChunk{Reasoning: rText, ProviderID: p.providerID, ModelID: model, APIKeySuffix: keySuffix}
						}
					}
				}

				// Tool calls (accumulate across chunks)
				if len(delta.ToolCalls) > 0 {
					if toolCallMap == nil {
						toolCallMap = make(map[int]*toolCallAccumulator)
					}
					for _, tc := range delta.ToolCalls {
						idx := int(tc.Index)
						if _, ok := toolCallMap[idx]; !ok {
							toolCallMap[idx] = &toolCallAccumulator{}
						}
						acc := toolCallMap[idx]
						if tc.ID != "" {
							acc.ID = tc.ID
						}
						if tc.Function.Name != "" {
							acc.Name = tc.Function.Name
						}
						acc.Arguments += tc.Function.Arguments
					}
				}

				if chunk.Choices[0].FinishReason != "" {
					c := chunk
					finalChunk = &c
					sawFinish = true
				}
			}

			// Usage-only chunk arrives after finish_reason; merge it.
			if chunk.Usage.TotalTokens > 0 || chunk.Usage.PromptTokens > 0 {
				if finalChunk == nil {
					c := chunk
					finalChunk = &c
				} else {
					finalChunk.Usage = chunk.Usage
				}
			}
		}

		if pendingChunk != nil {
			handleChunk(*pendingChunk)
		}
		for stream.Next() {
			handleChunk(stream.Current())
		}

		final := buildFinalChunk(contentBuilder, toolCallMap, finalChunk)
		// The final chunk carries the WHOLE think for the call, the same
		// contract Content follows. Only the open-model path populates it:
		// WithIncludeReasoning on its own keeps emitting deltas and nothing
		// else, exactly as before.
		if captureReasoning {
			final.Reasoning = reasoningBuilder.String()
			final.ReasoningDetails = details.result()
		}
		// Surface stream errors so callers see HTTP 4xx/5xx, malformed SSE,
		// connection drops, etc. Without this the agent silently sees an
		// empty final chunk and looks "successful but mute." The pre-
		// content failure path is now handled by the synchronous probe
		// above; this branch covers mid-stream errors (after at least
		// one chunk has been emitted).
		//
		// Narrow exception — a JSON *syntax* error that surfaces AFTER the model
		// already emitted a finish_reason. Some OpenAI-compatible servers (vLLM /
		// NeuralWatt) append non-standard SSE *comment* frames (": energy …",
		// ": cost …") after the usage chunk; openai-go's Stream wrapper turns each
		// comment into an empty-Data event and runs json.Unmarshal("") on it,
		// which returns *json.SyntaxError ("unexpected end of JSON input"). By
		// that point the reply is already fully assembled from the pre-finish
		// deltas, so this is post-completion noise. We drop ONLY this case:
		//   - the error must be a *json.SyntaxError (a typed parse failure), and
		//   - a finish_reason must have been seen (the reply is complete).
		// Everything else still propagates: server "error" events, connection
		// drops / network errors, and any malformed chunk that arrives mid-reply
		// (before finish_reason — e.g. a truncated content delta).
		if err := stream.Err(); err != nil {
			var syntaxErr *json.SyntaxError
			trailingTelemetryNoise := sawFinish && errors.As(err, &syntaxErr)
			if !trailingTelemetryNoise {
				final.Error = fmt.Errorf("openai stream: %w", err)
			}
		}
		// Provenance lives on the final chunk — same place Usage is set,
		// which is where the loop attributes cost.
		final.ProviderID = p.providerID
		final.ModelID = model
		final.APIKeySuffix = keySuffix
		ch <- final
	}()

	return ch, nil
}

// Translator returns the OpenAI message translator.
func (p *Provider) Translator() provider.Translator { return p.translator }

// buildFinalChunk assembles the final StreamChunk from accumulated data.
func buildFinalChunk(content string, tcm map[int]*toolCallAccumulator, chunk *openai.ChatCompletionChunk) provider.StreamChunk {
	var tcs []message.ToolCall
	for _, acc := range tcm {
		if acc.Name != "" {
			tcs = append(tcs, message.ToolCall{
				ID:        acc.ID,
				Name:      acc.Name,
				Arguments: json.RawMessage(acc.Arguments),
			})
		}
	}

	sc := provider.StreamChunk{
		Content:   content,
		ToolCalls: tcs,
		IsFinal:   true,
	}

	if chunk != nil {
		sc.Usage = &provider.Usage{
			InputTokens:  int(chunk.Usage.PromptTokens),
			OutputTokens: int(chunk.Usage.CompletionTokens),
			// OpenAI carries prompt_tokens_details on the final usage chunk
			// when stream_options.include_usage is set. Omitting it here
			// was the silent cost-tracking bug: cache hits read as zero,
			// so InputUSD was billed at full rate and SavingsUSD stayed 0.
			CachedTokens:     int(chunk.Usage.PromptTokensDetails.CachedTokens),
			CacheWriteTokens: int(chunk.Usage.PromptTokensDetails.CacheWriteTokens),
			// OpenRouter-style gateways report the actual USD in usage.cost,
			// which the SDK schema doesn't model — read it from the raw JSON.
			Cost: extractCostField(chunk.Usage.RawJSON()),
		}
	}

	return sc
}

// toolCallAccumulator accumulates partial tool call data across streaming chunks.
type toolCallAccumulator struct {
	ID        string
	Name      string
	Arguments string
}

// Translator converts between universal messages and OpenAI-native format.
type Translator struct {
	model       string
	maxTokens   int
	temperature float64

	// openModel decides whether assistant turns replay their thinking and
	// under which field name. Nil for every provider that didn't opt in.
	openModel *OpenModelReasoning
}

// SupportsPDF reports wire support. The selected model must also accept PDFs.
func (*Translator) SupportsPDF() bool { return true }

// ToNative converts universal messages to OpenAI's chat completion params.
// The system prompt is injected as the first message (NOT from History).
func (t *Translator) ToNative(systemPrompt string, messages []message.Message, tools []*tool.Tool) any {
	var openaiMessages []openai.ChatCompletionMessageParamUnion

	// System prompt first (never from History)
	if systemPrompt != "" {
		openaiMessages = append(openaiMessages, openai.SystemMessage(systemPrompt))
	}

	// Convert history messages
	for _, msg := range messages {
		switch msg.Type {
		case message.MessageSystem:
			openaiMessages = append(openaiMessages, openai.SystemMessage(msg.Content))
		case message.MessageUser:
			openaiMessages = append(openaiMessages, buildUserMessage(msg))
		case message.MessageAssistant:
			if len(msg.ToolCalls) > 0 {
				params := openai.ChatCompletionAssistantMessageParam{}
				if msg.Content != "" {
					params.Content = openai.ChatCompletionAssistantMessageParamContentUnion{
						OfString: openai.String(msg.Content),
					}
				}
				// v3 made tool calls a union (function vs custom tools);
				// the framework only emits function calls.
				params.ToolCalls = make([]openai.ChatCompletionMessageToolCallUnionParam, len(msg.ToolCalls))
				for i, tc := range msg.ToolCalls {
					params.ToolCalls[i] = openai.ChatCompletionMessageToolCallUnionParam{
						OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
							ID: tc.ID,
							Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
								Name:      tc.Name,
								Arguments: string(tc.Arguments),
							},
						},
					}
				}
				if echo := t.openModel.echoFields(msg); echo != nil {
					params.SetExtraFields(echo)
				}
				openaiMessages = append(openaiMessages, openai.ChatCompletionMessageParamUnion{
					OfAssistant: &params,
				})
			} else {
				am := openai.AssistantMessage(msg.Content)
				if echo := t.openModel.echoFields(msg); echo != nil {
					am.OfAssistant.SetExtraFields(echo)
				}
				openaiMessages = append(openaiMessages, am)
			}
		case message.MessageTool:
			openaiMessages = append(openaiMessages, openai.ToolMessage(msg.Content, msg.ToolID))
		}
	}

	// Convert tools
	var openaiTools []openai.ChatCompletionToolUnionParam
	if len(tools) > 0 {
		openaiTools = make([]openai.ChatCompletionToolUnionParam, len(tools))
		for i, tl := range tools {
			openaiTools[i] = openai.ChatCompletionToolUnionParam{
				OfFunction: &openai.ChatCompletionFunctionToolParam{
					Type: "function",
					Function: shared.FunctionDefinitionParam{
						Name:        tl.Name(),
						Description: openai.String(tl.Description()),
						Parameters:  shared.FunctionParameters(tl.SchemaMap()),
					},
				},
			}
		}
	}

	params := openai.ChatCompletionNewParams{
		Messages: openaiMessages,
		Model:    shared.ChatModel(t.model),
	}
	// Only set temperature when one is configured. The zero value means
	// "unset" — omit the field so the provider's own default applies. This
	// is required by reasoning models (gpt-5.x, o-series) that reject any
	// explicit temperature other than 1. Chat / ChatStream apply the same
	// non-zero guard for the per-request override.
	if t.temperature != 0 {
		params.Temperature = openai.Float(t.temperature)
	}
	// Token cap is set by Chat / ChatStream, not here — they know the
	// effective model after request-level overrides and route to either
	// MaxTokens or MaxCompletionTokens accordingly. Doing it in the
	// translator would re-introduce the v0.0.2 bug where gpt-5 / o-series
	// models received the legacy max_tokens field and got rejected by
	// the API.
	if len(openaiTools) > 0 {
		params.Tools = openaiTools
	}

	return params
}

func inlineDataURL(p message.Part) string {
	return "data:" + p.MimeType + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
}

func pdfFilename(name string) string {
	if strings.TrimSpace(name) == "" {
		return "document.pdf"
	}
	return name
}

// Preserve the plain string wire format for text-only messages.
func buildUserMessage(msg message.Message) openai.ChatCompletionMessageParamUnion {
	if isPureText(msg) {
		return openai.UserMessage(textOf(msg))
	}
	parts := make([]openai.ChatCompletionContentPartUnionParam, 0, len(msg.Parts))
	for _, p := range msg.Parts {
		switch p.Type {
		case message.PartText:
			if p.Text != "" {
				parts = append(parts, openai.TextContentPart(p.Text))
			}
		case message.PartImageURL:
			parts = append(parts, openai.ImageContentPart(
				openai.ChatCompletionContentPartImageImageURLParam{URL: p.URL},
			))
		case message.PartImage:
			parts = append(parts, openai.ImageContentPart(
				openai.ChatCompletionContentPartImageImageURLParam{URL: inlineDataURL(p)},
			))
		case message.PartFile:
			if p.MimeType == message.MIMETypePDF {
				parts = append(parts, openai.FileContentPart(openai.ChatCompletionContentPartFileFileParam{
					Filename: openai.String(pdfFilename(p.Name)),
					FileData: openai.String(inlineDataURL(p)),
				}))
			}
		}
	}
	return openai.UserMessage(parts)
}

// isPureText returns true when a message has no Parts (legacy) or every
// Part is a text Part. Used as the fast-path gate in buildUserMessage.
func isPureText(msg message.Message) bool {
	if len(msg.Parts) == 0 {
		return true
	}
	for _, p := range msg.Parts {
		if p.Type != message.PartText {
			return false
		}
	}
	return true
}

// textOf returns the textual content of a message. Prefers Parts if present
// (multi-modal builds set both Content and Parts) and falls back to the
// legacy Content field for messages built without Parts.
func textOf(msg message.Message) string {
	if len(msg.Parts) == 0 {
		return msg.Content
	}
	if msg.Content != "" {
		return msg.Content
	}
	// Last resort: concatenate text parts.
	var b strings.Builder
	for _, p := range msg.Parts {
		if p.Type == message.PartText {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// FromNative converts an OpenAI ChatCompletion response to universal format.
func (t *Translator) FromNative(response any) (*provider.LLMResponse, error) {
	chat, ok := response.(*openai.ChatCompletion)
	if !ok {
		return nil, fmt.Errorf("expected *openai.ChatCompletion, got %T", response)
	}

	result := &provider.LLMResponse{
		Usage: provider.Usage{
			InputTokens:      int(chat.Usage.PromptTokens),
			OutputTokens:     int(chat.Usage.CompletionTokens),
			CachedTokens:     int(chat.Usage.PromptTokensDetails.CachedTokens),
			CacheWriteTokens: int(chat.Usage.PromptTokensDetails.CacheWriteTokens),
			// OpenRouter-style gateways report the actual USD in usage.cost,
			// which the SDK schema doesn't model — read it from the raw JSON.
			Cost: extractCostField(chat.Usage.RawJSON()),
		},
	}

	if len(chat.Choices) == 0 {
		return result, nil
	}

	choice := chat.Choices[0]

	// Content
	result.Content = choice.Message.Content

	// Tool calls
	if len(choice.Message.ToolCalls) > 0 {
		result.ToolCalls = make([]message.ToolCall, len(choice.Message.ToolCalls))
		for i, tc := range choice.Message.ToolCalls {
			result.ToolCalls[i] = message.ToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: json.RawMessage(tc.Function.Arguments),
			}
		}
	}

	if choice.FinishReason == "stop" && len(result.ToolCalls) == 0 {
		result.IsFinal = true
	}

	return result, nil
}
