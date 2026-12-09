package anthropic

import "strings"

// thinkingMode says how a Claude model accepts thinking configuration. The
// wire contract changed twice across the 4.x line, and sending the wrong
// shape is a hard 400 rather than a silently-ignored field:
//
//   - Pre-4.6 models take {"type":"enabled","budget_tokens":N}.
//   - 4.6 accepts both that and {"type":"adaptive"} (budget_tokens deprecated).
//   - 4.7 onward REMOVED budget_tokens — only adaptive, with depth controlled
//     by output_config.effort.
//   - Fable 5 / Mythos always think and reject any explicit thinking config,
//     including {"type":"disabled"} — the parameter must be omitted entirely.
//   - Opus 5.5 also always thinks: {"type":"disabled"} and budget_tokens are
//     a 400, but {"type":"adaptive"} is accepted as equivalent to omitting it,
//     so the adaptive path (which never sends "disabled") serves it.
type thinkingMode int

const (
	// thinkingLegacyBudget sends {"type":"enabled","budget_tokens":N}.
	thinkingLegacyBudget thinkingMode = iota
	// thinkingAdaptive sends {"type":"adaptive"} plus output_config.effort.
	thinkingAdaptive
	// thinkingAlwaysOn sends no thinking field at all; effort still applies.
	thinkingAlwaysOn
)

// modelCaps records the per-model request-surface differences the provider
// has to respect.
type modelCaps struct {
	thinking thinkingMode

	// sampling reports whether temperature / top_p / top_k are accepted.
	// Opus 4.7 onward, Sonnet 5, Opus 5 and Fable 5 removed them and 400 on
	// a non-default value.
	sampling bool

	// effort reports whether output_config.effort is accepted.
	effort bool

	// rejectsForcedTools reports that tool_choice "any" / "tool" is a 400.
	// Opus 5.5, Sonnet 5.5 and Fable / Mythos 5.1 and 5.2 reject forced tool use.
	rejectsForcedTools bool

	// midConversationSystem reports that {"role":"system"} messages are
	// accepted inside messages without a beta header.
	midConversationSystem bool

	// streamMaxTokens is the max_tokens a streaming request gets when the
	// caller set none. Zero keeps the provider default. Thinking counts
	// against max_tokens, so the 16K default starves models that think by
	// default and can write 128K.
	streamMaxTokens int
}

// claude5StreamMaxTokens is the streaming max_tokens default for the Claude 5
// family, half of its 128K output ceiling.
const claude5StreamMaxTokens = 64000

// capsTable maps a model-id prefix to its capabilities. Lookup takes the
// LONGEST matching prefix, so "claude-opus-4-7" wins over "claude-opus-4"
// for "claude-opus-4-7-20260301" — the same resolution rule the cost
// registry uses, and for the same reason: the 4.x line is not uniform.
var capsTable = map[string]modelCaps{
	"claude-fable-5-2":  {thinking: thinkingAdaptive, effort: true, rejectsForcedTools: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-mythos-5-2": {thinking: thinkingAdaptive, effort: true, rejectsForcedTools: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},

	// Thinking always on, no sampling params. The 5.1 releases also refuse
	// forced tool use.
	"claude-fable-5-1":  {thinking: thinkingAlwaysOn, sampling: false, effort: true, rejectsForcedTools: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-mythos-5-1": {thinking: thinkingAlwaysOn, sampling: false, effort: true, rejectsForcedTools: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-fable-5":    {thinking: thinkingAlwaysOn, sampling: false, effort: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-mythos-5":   {thinking: thinkingAlwaysOn, sampling: false, effort: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-mythos":     {thinking: thinkingAlwaysOn, sampling: false, effort: true, midConversationSystem: true},

	// Adaptive-only, no sampling params.
	"claude-opus-5-5":   {thinking: thinkingAdaptive, sampling: false, effort: true, rejectsForcedTools: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-opus-5":     {thinking: thinkingAdaptive, sampling: false, effort: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-sonnet-5-5": {thinking: thinkingAdaptive, sampling: false, effort: true, rejectsForcedTools: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-sonnet-5":   {thinking: thinkingAdaptive, sampling: false, effort: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-haiku-5-5":  {thinking: thinkingAdaptive, sampling: false, effort: true, midConversationSystem: true, streamMaxTokens: claude5StreamMaxTokens},
	"claude-opus-4-8":   {thinking: thinkingAdaptive, sampling: false, effort: true, midConversationSystem: true},
	"claude-opus-4-7":   {thinking: thinkingAdaptive, sampling: false, effort: true},

	// 4.6: adaptive is recommended and effort is GA, but sampling params
	// still work and budget_tokens is merely deprecated.
	"claude-opus-4-6":   {thinking: thinkingAdaptive, sampling: true, effort: true},
	"claude-sonnet-4-6": {thinking: thinkingAdaptive, sampling: true, effort: true},

	// 4.5 Opus: no adaptive thinking, but effort exists (low/medium/high).
	"claude-opus-4-5": {thinking: thinkingLegacyBudget, sampling: true, effort: true},

	// Everything older: budget_tokens only, no effort.
	"claude-opus-4":   {thinking: thinkingLegacyBudget, sampling: true, effort: false},
	"claude-sonnet-4": {thinking: thinkingLegacyBudget, sampling: true, effort: false},
	"claude-haiku-4":  {thinking: thinkingLegacyBudget, sampling: true, effort: false},
	"claude-3":        {thinking: thinkingLegacyBudget, sampling: true, effort: false},
	"claude-2":        {thinking: thinkingLegacyBudget, sampling: true, effort: false},
}

// defaultCaps is what an unrecognised id gets. It follows the CURRENT
// Anthropic contract (adaptive, no sampling params) rather than the legacy
// one, because every model released since Opus 4.7 works that way and the
// legacy shape is a hard 400 on all of them. An unknown id is far more
// likely to be a model newer than this table than one older than it.
//
// Gateways that proxy a non-Claude model behind the Anthropic wire format
// can override the whole decision with WithThinkingCompat.
//
// Mid-conversation system messages stay off: a model without them rejects
// the request, while leaving them off only costs cache hits.
var defaultCaps = modelCaps{thinking: thinkingAdaptive, sampling: false, effort: true}

// idPrefixes are the routing prefixes cloud platforms prepend to an
// otherwise first-party model id: Bedrock uses "anthropic.<id>", and a
// Bedrock cross-region inference profile prepends a geo on top of that
// ("us.anthropic.<id>"). Newer models on Bedrock are only invocable
// through an inference profile, so the geo form is the common one.
var idPrefixes = []string{"us.", "eu.", "apac.", "us-gov.", "global.", "anthropic."}

// lookupCaps resolves a model id to its capabilities via longest-prefix
// match. Platform routing prefixes are stripped first so a Bedrock-fronted
// Claude resolves the same as the first-party id — otherwise an
// inference-profile id falls through to defaultCaps and an older model
// would be sent the wrong thinking shape.
func lookupCaps(model string) modelCaps {
	m := model
	for changed := true; changed; {
		changed = false
		for _, p := range idPrefixes {
			if strings.HasPrefix(m, p) {
				m = m[len(p):]
				changed = true
			}
		}
	}

	var bestKey string
	var best modelCaps
	for k, c := range capsTable {
		if !familyPrefix(m, k) {
			continue
		}
		if len(k) > len(bestKey) {
			bestKey, best = k, c
		}
	}
	if bestKey == "" {
		return defaultCaps
	}
	return best
}

// familyPrefix reports whether key is a family-level prefix of model. The
// prefix must end at end-of-string or at a `-`/`.`/`@` boundary, so
// "claude-opus-4" does not match "claude-opus-45" while it still matches
// "claude-opus-4-1-20250805" and the Vertex form "claude-opus-4-5@20251101".
func familyPrefix(model, key string) bool {
	if key == "" || !strings.HasPrefix(model, key) {
		return false
	}
	if len(model) == len(key) {
		return true
	}
	switch model[len(key)] {
	case '-', '.', '@':
		return true
	}
	return false
}
