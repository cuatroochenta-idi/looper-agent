package google

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cuatroochenta-idi/looper-agent/message"
	"github.com/cuatroochenta-idi/looper-agent/provider"

	"google.golang.org/genai"
)

func TestInlinePDF(t *testing.T) {
	pdf := []byte("%PDF-1.7\n\xff\xfe\n%%EOF")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Contents []genai.Content }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(body.Contents) != 1 || len(body.Contents[0].Parts) != 3 {
			t.Errorf("unexpected contents: %+v", body.Contents)
		} else {
			parts := body.Contents[0].Parts
			blob := parts[1].InlineData
			if parts[0].Text != "Read" || parts[2].Text != "Done" || blob == nil || blob.MIMEType != "application/pdf" || !bytes.Equal(blob.Data, pdf) {
				t.Errorf("unexpected PDF parts: %+v", parts)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`))
	}))
	defer srv.Close()
	p := NewProvider("test-key")
	if !p.translator.SupportsPDF() {
		t.Fatal("translator must advertise PDF support")
	}
	client, err := genai.NewClient(t.Context(), &genai.ClientConfig{
		APIKey: "test-key", Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	p.client = client
	_, err = p.Chat(t.Context(), provider.LLMRequest{Messages: []message.Message{message.NewUserMessageWithParts(
		message.TextPart("Read"), message.FilePart("fixture.pdf", "application/pdf", pdf), message.TextPart("Done"),
	)}})
	if err != nil {
		t.Fatal(err)
	}
}
