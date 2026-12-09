package google

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cuatroochenta-idi/looper-agent/message"
	"github.com/cuatroochenta-idi/looper-agent/provider"
	"google.golang.org/genai"
)

func TestThinkingConfigByModel(t *testing.T) {
	p := NewProvider("key", WithModel("gemini-4-hydrogen"), WithReasoningEffort(provider.ReasoningEffortXHigh))
	tests := []struct {
		model      string
		reasoning  *provider.ReasoningConfig
		level      genai.ThinkingLevel
		wantBudget *int32
		wantError  bool
	}{
		{level: genai.ThinkingLevelXhigh},
		{"gemini-4-carbon", &provider.ReasoningConfig{Effort: provider.ReasoningEffortLow}, genai.ThinkingLevelLow, nil, false},
		{"models/gemini-4-neon", &provider.ReasoningConfig{Effort: provider.ReasoningEffortMedium}, genai.ThinkingLevelMedium, nil, false},
		{"gemini-4-argon", &provider.ReasoningConfig{BudgetTokens: 8192}, genai.ThinkingLevelHigh, nil, false},
		{"gemini-3.1-flash-lite", &provider.ReasoningConfig{Effort: provider.ReasoningEffortMinimal}, genai.ThinkingLevelMinimal, nil, false},
		{"gemini-2.5-flash-lite", &provider.ReasoningConfig{BudgetTokens: 512}, "", genai.Ptr(int32(512)), false},
		{"gemini-2.5-flash-lite", &provider.ReasoningConfig{Effort: provider.ReasoningEffortDisabled}, "", genai.Ptr(int32(0)), false},
		{"gemini-4-carbon", nil, "", nil, true},
		{"gemini-4-neon", &provider.ReasoningConfig{Effort: provider.ReasoningEffortMax}, "", nil, true},
	}
	for i, tc := range tests {
		t.Run(fmt.Sprintf("%d-%s", i, tc.model), func(t *testing.T) {
			req, _, err := p.buildRequest(provider.LLMRequest{Model: tc.model, Reasoning: tc.reasoning})
			if tc.wantError && err != nil {
				return
			}
			if err != nil || tc.wantError {
				t.Fatalf("buildRequest: %v, want error %v", err, tc.wantError)
			}
			cfg := req.Config.ThinkingConfig
			if cfg == nil || cfg.ThinkingLevel != tc.level ||
				(tc.wantBudget == nil) != (cfg.ThinkingBudget == nil) ||
				(tc.wantBudget != nil && *cfg.ThinkingBudget != *tc.wantBudget) {
				t.Fatalf("unexpected thinking config: %+v", cfg)
			}
		})
	}
}

func TestGemini4ThinkingWire(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			GenerationConfig struct {
				Temperature    *float64
				ThinkingConfig struct {
					ThinkingLevel   string
					ThinkingBudget  *int32
					IncludeThoughts bool
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		config := req.GenerationConfig.ThinkingConfig
		if config.ThinkingLevel != "XHIGH" || config.ThinkingBudget != nil ||
			!config.IncludeThoughts || req.GenerationConfig.Temperature != nil {
			t.Errorf("unexpected config: %+v", req.GenerationConfig)
		}
		const response = `{"candidates":[{"content":{"role":"model","parts":[{"text":"summary","thought":true},{"text":"answer","thoughtSignature":"YWJj"}]},"finishReason":"STOP"}]}`
		if r.URL.Query().Get("alt") == "sse" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\n", response)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, response)
	}))
	defer server.Close()

	p := NewProvider("key", WithModel("gemini-4-hydrogen"))
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey: "key", Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: server.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	p.client = client

	req := provider.LLMRequest{
		Messages:  []message.Message{message.NewUserMessage("hi")},
		Reasoning: &provider.ReasoningConfig{Effort: provider.ReasoningEffortXHigh, IncludeInOutput: true},
	}
	response, err := p.Chat(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "answer" || response.Reasoning != "summary" || len(response.ReasoningDetails) == 0 {
		t.Fatalf("unexpected response: %+v", response)
	}

	stream, err := p.ChatStream(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var final provider.StreamChunk
	var summary string
	for chunk := range stream {
		if chunk.Error != nil {
			t.Fatal(chunk.Error)
		}
		summary += chunk.Reasoning
		if chunk.IsFinal {
			final = chunk
		}
	}
	if final.Content != "answer" || summary != "summary" || string(final.ReasoningDetails) != string(response.ReasoningDetails) {
		t.Fatalf("unexpected final chunk: %+v, summary %q", final, summary)
	}

	history := append(req.Messages, message.NewAssistantMessageWithReasoning(final.Content, nil, summary, final.ReasoningDetails))
	native := p.Translator().ToNative("", history, nil).(*genaiRequest)
	if part := native.Contents[1].Parts[0]; part.Text != "answer" || string(part.ThoughtSignature) != "abc" {
		t.Fatalf("signed text did not survive replay: %+v", part)
	}
}
