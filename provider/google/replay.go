package google

import (
	"encoding/json"
	"strings"

	"github.com/cuatroochenta-idi/looper-agent/message"
	"google.golang.org/genai"
)

type replayPart struct {
	Text      string `json:"text,omitempty"`
	Signature []byte `json:"signature,omitempty"`
	ToolCall  bool   `json:"tool_call,omitempty"`
}

type geminiReplay struct {
	Parts            []replayPart `json:"gemini_parts"`
	hasTextSignature bool
}

func (r *geminiReplay) add(part *genai.Part) {
	switch {
	case part.FunctionCall != nil:
		r.Parts = append(r.Parts, replayPart{ToolCall: true})
	case !part.Thought && (part.Text != "" || len(part.ThoughtSignature) > 0):
		r.hasTextSignature = r.hasTextSignature || len(part.ThoughtSignature) > 0
		r.Parts = append(r.Parts, replayPart{Text: part.Text, Signature: part.ThoughtSignature})
	}
}

func (r *geminiReplay) details() json.RawMessage {
	if !r.hasTextSignature {
		return nil
	}
	details, _ := json.Marshal(r)
	return details
}

func replayAssistantParts(msg message.Message, toolParts []*genai.Part) []*genai.Part {
	var replay geminiReplay
	if json.Unmarshal(msg.ReasoningDetails, &replay) != nil || len(replay.Parts) == 0 {
		return nil
	}

	var text strings.Builder
	var calls int
	parts := make([]*genai.Part, 0, len(replay.Parts))
	for _, part := range replay.Parts {
		if part.ToolCall {
			if calls >= len(toolParts) {
				return nil
			}
			parts = append(parts, toolParts[calls])
			calls++
			continue
		}
		text.WriteString(part.Text)
		parts = append(parts, &genai.Part{Text: part.Text, ThoughtSignature: part.Signature})
	}
	if calls != len(toolParts) || text.String() != msg.Content {
		return nil
	}
	return parts
}
