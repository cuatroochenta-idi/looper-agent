package looper

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cuatroochenta-idi/looper-agent/provider"
	"github.com/cuatroochenta-idi/looper-agent/provider/openai"
)

type cancelAfterOpen struct {
	*openai.Provider
	cancel context.CancelFunc
}

func (p cancelAfterOpen) ChatStream(ctx context.Context, req provider.LLMRequest) (<-chan provider.StreamChunk, error) {
	stream, err := p.Provider.ChatStream(ctx, req)
	if err == nil {
		p.cancel()
	}

	return stream, err
}

func TestRun_CancelledResponsesStreamEndsTrace(t *testing.T) {
	sink := &recordingSink{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: response.created\ndata: {\"type\":\"response.created\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	p := openai.NewProvider("sk-test", openai.WithBaseURL(srv.URL), openai.WithAPI(openai.APIResponses), openai.WithModel("gpt-6.2-sol"))
	agent := MustNewAgent(cancelAfterOpen{p, cancel}, "test", WithTraceSink(sink))
	result, err := agent.Run(ctx, "go")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("run error = %v, want cancellation", err)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()

	if len(sink.events) < 2 || sink.events[0].Type != TraceRunStart || sink.events[len(sink.events)-1].Type != TraceRunEnd {
		t.Fatalf("missing lifecycle markers: %+v", sink.events)
	}

	var end RunEndData
	if err := json.Unmarshal(sink.events[len(sink.events)-1].Data, &end); err != nil {
		t.Fatal(err)
	}
	if end.Status == "completed" || end.Status != result.Status || end.Turns != result.Turns {
		t.Fatalf("unexpected run_end: %+v", end)
	}
}
