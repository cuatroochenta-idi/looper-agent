// Package web implements the Looper Agent debug panel backend: an in-memory
// store of agent runs exposed over a JSON REST API (/api/state/*) and a typed
// JSON SSE stream (/api/events). A SolidJS SPA (embedded via internal/web/ui)
// renders it; the server ships no HTML view layer. Step events emitted by the
// framework loop — or ingested over POST /ingest — are converted into
// TimelineStep records and grouped into a hierarchical timeline per request.
package web

import (
	"context"
	"time"
)

// ─── Step / runner contract ───────────────────────────────────────────────────

// StepKind classifies a single event in an agent run.
type StepKind string

const (
	StepKindSystemPrompt StepKind = "system_prompt"
	StepKindLLMCall      StepKind = "llm_call"
	StepKindToolCall     StepKind = "tool_call"
	StepKindToolResult   StepKind = "tool_result"
	StepKindFinal        StepKind = "final_response"
	StepKindUserInput    StepKind = "user_input"
	StepKindError        StepKind = "error"
	// StepKindReasoning carries an extended-thinking delta. Rendered apart
	// from the model's visible text so the operator can fold it away. The
	// string must match loop.StepReasoningChunk on the wire.
	StepKindReasoning StepKind = "reasoning_chunk"
	// StepKindStreamingChunk is a delta of the model's visible text response
	// emitted during a streaming turn. The trace builder accumulates these
	// per-turn into TurnNode.AssistantText so the operator can read what the
	// model actually said — including the "thought" text emitted alongside a
	// tool call.
	StepKindStreamingChunk StepKind = "streaming_chunk"
	// StepKindLLMResponse fires after each LLM call returns and carries
	// the turn's provenance — provider, model, fallback flag, usage.
	// Distinct from llm_call (which is the pre-call marker / spinner).
	StepKindLLMResponse StepKind = "llm_response"
)

// StepEvent is the per-step record the web UI consumes from a runner.
type StepEvent struct {
	Kind             StepKind
	Turn             int
	Content          string
	ToolName         string
	ToolArgs         string
	ToolCallID       string
	Err              string
	IsError          *bool
	InputTokens      int
	OutputTokens     int
	CachedTokens     int
	CacheWriteTokens int

	// Provider / Model / Fallback / APIKeySuffix mirror the loop.Step
	// provenance fields. Populated on usage-bearing steps and on every
	// streaming chunk so the trace UI can attribute each fragment to the
	// (provider, model, key) that produced it.
	Provider     string
	Model        string
	Fallback     bool
	APIKeySuffix string

	// Reasoning is the model's full thinking text for the turn and
	// FirstChunkMs / LatencyMs the LLM call's timings. Set on the
	// usage-bearing steps only.
	Reasoning    string
	FirstChunkMs int64
	LatencyMs    int64
}

// RunSummary is the final aggregate returned once a run finishes.
type RunSummary struct {
	Output           string
	Status           string
	Turns            int
	TotalUSD         float64
	CostEstimated    bool
	InputTokens      int
	OutputTokens     int
	CachedTokens     int
	CacheWriteTokens int
	Err              error
}

// RunFunc is the contract between the web UI and the framework.
type RunFunc func(ctx context.Context, input string) (<-chan StepEvent, <-chan RunSummary, error)

// ─── Stored run model ─────────────────────────────────────────────────────────

// RunStatus identifies the lifecycle stage of a run.
type RunStatus string

const (
	RunRunning      RunStatus = "running"
	RunCompleted    RunStatus = "completed"
	RunHaltedByTool RunStatus = "halted_by_tool"
	RunError        RunStatus = "error"
	// RunUnknown marks a run the sweeper gave up on: it stayed "running"
	// with no events past the idle cap, so its outcome is genuinely
	// unknown (process died or run_end was lost) — distinct from a run
	// that actively failed. Rendered neutral grey, not red.
	RunUnknown RunStatus = "unknown"
)

// TimelineStep is a single step persisted on a run for the detail view.
type TimelineStep struct {
	Kind             StepKind
	Turn             int
	Content          string
	ToolName         string
	ToolArgs         string
	ToolCallID       string
	Err              string
	IsError          *bool `json:",omitempty"`
	At               time.Time
	InputTokens      int
	OutputTokens     int
	CachedTokens     int
	CacheWriteTokens int

	// Provider / Model / Fallback are populated on usage-bearing steps
	// (StepKindLLMResponse, StepKindToolCall, StepKindFinal) so the
	// turn aggregator can stamp the (provider, model) bucket and flag
	// fallback calls in the trace UI. Empty on non-LLM steps.
	Provider string `json:",omitempty"`
	Model    string `json:",omitempty"`
	Fallback bool   `json:",omitempty"`

	// APIKeySuffix is the "****xxxx" surface of the API key that served
	// this step. Populated on StepKindLLMResponse and (when present in
	// the live stream) on StepKindStreamingChunk. Empty for keyless
	// providers and non-LLM steps.
	APIKeySuffix string `json:",omitempty"`

	// Reasoning is the turn's full thinking text. It rides on the
	// usage-bearing steps rather than the per-delta reasoning_chunk
	// events, which stripChunkSteps drops before a run is written out —
	// so this is the copy a reloaded trace still has.
	Reasoning string `json:",omitempty"`

	// FirstChunkMs / LatencyMs are the backing LLM call's
	// time-to-first-chunk and total duration, in milliseconds.
	FirstChunkMs int64 `json:",omitempty"`
	LatencyMs    int64 `json:",omitempty"`
}

// ProviderStat is the per-(Provider, Model) breakdown shown in the run
// header. Mirrors looper.ProviderStatsData but lives in the web layer so the
// API doesn't import the framework's wire types directly.
type ProviderStat struct {
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	Calls            int     `json:"calls"`
	FallbackCalls    int     `json:"fallback_calls,omitempty"`
	InputTokens      int     `json:"input_tokens,omitempty"`
	OutputTokens     int     `json:"output_tokens,omitempty"`
	CachedTokens     int     `json:"cached_tokens,omitempty"`
	CacheWriteTokens int     `json:"cache_write_tokens,omitempty"`
	TotalUSD         float64 `json:"total_usd,omitempty"`

	// Estimated is true when this entry's cost came from pricing tables
	// rather than an API-reported figure.
	Estimated bool `json:"estimated,omitempty"`
}

// RunRecord is the in-memory snapshot of an agent run.
type RunRecord struct {
	ID               string    `json:"id"`
	SessionID        string    `json:"session_id,omitempty"`
	ParentRunID      string    `json:"parent_run_id,omitempty"`
	ParentToolCallID string    `json:"parent_tool_call_id,omitempty"`
	Project          string    `json:"project,omitempty"`
	Input            string    `json:"input"`
	Output           string    `json:"output"`
	Status           RunStatus `json:"status"`
	Turns            int       `json:"turns"`
	TotalUSD         float64   `json:"total_usd"`
	// CostEstimated is true when TotalUSD was derived from pricing tables
	// rather than API-reported billing (i.e. any contributing call was
	// estimated). Lets the UI mark estimated figures with a "~".
	CostEstimated    bool      `json:"cost_estimated,omitempty"`
	Tokens           int       `json:"tokens"`
	InputTokens      int       `json:"input_tokens"`
	OutputTokens     int       `json:"output_tokens"`
	CachedTokens     int       `json:"cached_tokens"`
	CacheWriteTokens int       `json:"cache_write_tokens,omitempty"`
	StartedAt        time.Time `json:"started_at"`
	EndedAt          time.Time `json:"ended_at,omitzero"`
	// LastSeenAt is the timestamp of the most recent event anywhere in this
	// run's subtree (its own events plus descendants', propagated up the
	// parent chain on ingest). The stuck-run sweeper uses it so a busy
	// sub-agent keeps its whole parent chain alive instead of letting a slow
	// child mark the run "unknown".
	LastSeenAt time.Time      `json:"last_seen_at,omitzero"`
	Steps      []TimelineStep `json:"steps,omitempty"`

	// Providers is the per-(Provider, Model) breakdown when the run
	// used a multiprovider chain. Empty when single-provider.
	Providers []ProviderStat `json:"providers,omitempty"`

	// FallbackCalls is the total number of LLM calls that hit the
	// failover path during this run.
	FallbackCalls int `json:"fallback_calls,omitempty"`
}

// Clone returns a copy of the record safe to read outside the store lock.
// The struct is copied by value and the two slice fields get fresh headers;
// step/provider elements are plain value structs, so the copy never observes
// a concurrent append from the ingest path.
func (r *RunRecord) Clone() *RunRecord {
	if r == nil {
		return nil
	}
	c := *r
	c.Steps = append([]TimelineStep(nil), r.Steps...)
	c.Providers = append([]ProviderStat(nil), r.Providers...)
	return &c
}

// Duration returns the wall-clock time the run has been or was running.
func (r *RunRecord) Duration() time.Duration {
	end := r.EndedAt
	if end.IsZero() {
		end = time.Now()
	}
	return end.Sub(r.StartedAt)
}

// IsStuck returns true when the run is still "running" but no events have
// landed in idleThreshold. The sweeper auto-finalizes after a longer
// window; this lower threshold lets the chat bubble flag a probably-dead
// run before the sweep tick fires so operators don't stare at a fake
// "thinking…" spinner.
func (r *RunRecord) IsStuck(idleThreshold time.Duration) bool {
	if r.Status != RunRunning {
		return false
	}
	// LastSeenAt reflects the most recent event in this run's subtree, so a
	// run whose sub-agent is actively working is not flagged stuck. Fall back
	// to StartedAt / last step for runs persisted before LastSeenAt existed.
	last := r.LastSeenAt
	if last.IsZero() {
		last = r.StartedAt
		if n := len(r.Steps); n > 0 {
			if t := r.Steps[n-1].At; t.After(last) {
				last = t
			}
		}
	}
	return time.Since(last) > idleThreshold
}
