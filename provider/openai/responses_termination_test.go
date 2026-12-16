package openai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/cuatroochenta-idi/looper-agent/provider"
)

const solModel = "gpt-6.2-sol"

func TestResponsesStream_EmptyBodyFailsAtOpen(t *testing.T) {
	srv := newResponsesSSEServer(t, nil)
	defer srv.Close()

	p := NewProvider("sk-test", WithBaseURL(srv.URL), WithAPI(APIResponses), WithModel(solModel))
	ch, err := p.ChatStream(t.Context(), provider.LLMRequest{})
	if ch != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("empty stream returned (%v, %v), want a synchronous unexpected EOF", ch, err)
	}
}

func TestResponsesStream_RequiresTerminalEvent(t *testing.T) {
	srv := newResponsesSSEServer(t, []string{
		sseFrame("response.created", createdEventData),
		sseFrame(eventTypeOutputTextDelta, `{"type":"response.output_text.delta","delta":"partial"}`),
	})
	defer srv.Close()

	p := NewProvider("sk-test", WithBaseURL(srv.URL), WithAPI(APIResponses), WithModel(solModel))
	ch, err := p.ChatStream(t.Context(), provider.LLMRequest{})
	if err != nil {
		t.Fatal(err)
	}

	var last provider.StreamChunk
	for last = range ch {
	}

	if !last.IsFinal || !errors.Is(last.Error, io.ErrUnexpectedEOF) || last.ModelID != solModel {
		t.Fatalf("truncated stream ended with %+v", last)
	}
}

func TestResponsesStream_TerminalEventDoesNotWaitForHTTPClosure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseFrame(eventTypeResponseCompleted,
			`{"type":"response.completed","response":`+finalTextResponseBody+`}`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	p := NewProvider("sk-test", WithBaseURL(srv.URL), WithAPI(APIResponses), WithModel(solModel))
	ch, err := p.ChatStream(ctx, provider.LLMRequest{})
	if err != nil {
		t.Fatal(err)
	}

	last := <-ch
	if !last.IsFinal || last.Error != nil || last.Usage == nil || ctx.Err() != nil {
		t.Fatalf("terminal frame delayed or lost: %+v, ctx=%v", last, ctx.Err())
	}
}
