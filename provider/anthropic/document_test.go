package anthropic

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cuatroochenta-idi/looper-agent/message"
	"github.com/cuatroochenta-idi/looper-agent/provider"
)

func TestChatSendsInlinePDF(t *testing.T) {
	var sent struct {
		Messages []struct {
			Content []struct {
				Type   string
				Title  string
				Text   string
				Source struct {
					Type      string
					MediaType string `json:"media_type"`
					Data      string
				}
			}
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(plainMessage))
	}))
	defer srv.Close()

	pdf := []byte("%PDF-1.4\n%\xff\xfe\n%%EOF")
	p := NewProvider("test-key", WithBaseURL(srv.URL))
	if !p.translator.SupportsPDF() {
		t.Fatal("translator must advertise PDF support")
	}
	_, err := p.Chat(t.Context(), provider.LLMRequest{Messages: []message.Message{
		message.NewUserMessageWithParts(message.TextPart("Summarize the attachment"), message.FilePart("fixture.pdf", "application/pdf", pdf)),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(sent.Messages) != 1 || len(sent.Messages[0].Content) != 2 {
		t.Fatalf("want one message with text followed by a PDF, got %+v", sent.Messages)
	}
	if prompt := sent.Messages[0].Content[0]; prompt.Type != "text" || prompt.Text != "Summarize the attachment" {
		t.Fatalf("unexpected first content block: %+v", prompt)
	}
	block := sent.Messages[0].Content[1]
	if block.Type != "document" || block.Title != "fixture.pdf" || block.Source.Type != "base64" || block.Source.MediaType != "application/pdf" {
		t.Fatalf("unexpected PDF block: %+v", block)
	}
	raw, err := base64.StdEncoding.DecodeString(block.Source.Data)
	if err != nil || !bytes.Equal(raw, pdf) {
		t.Fatalf("attachment bytes changed: %x, err %v", raw, err)
	}
}
