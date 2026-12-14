package openai

import (
	"encoding/base64"
	"reflect"
	"testing"

	"github.com/cuatroochenta-idi/looper-agent/message"
	"github.com/cuatroochenta-idi/looper-agent/provider"
)

func TestInlinePDF(t *testing.T) {
	const chatResponse = `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`
	pdf := []byte("%PDF-1.7\n\xff\xfe\n%%EOF")
	data := "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdf)
	req := provider.LLMRequest{Messages: []message.Message{message.NewUserMessageWithParts(
		message.TextPart("Read"),
		message.FilePart("first.pdf", "application/pdf", pdf),
		message.FilePart("skip.zip", "application/zip", pdf),
		message.FilePart("", "application/pdf", pdf),
		message.TextPart("Done"),
	)}}
	for _, tc := range []struct {
		api                    API
		field, textType, reply string
	}{
		{APIResponses, "input", "input_text", finalTextResponseBody},
		{APIChatCompletions, "messages", "text", chatResponse},
	} {
		t.Run(string(tc.api), func(t *testing.T) {
			var path string
			var request map[string]any
			srv := captureResponsesServer(tc.reply, &path, &request)
			defer srv.Close()
			p := NewProvider("test-key", WithBaseURL(srv.URL), WithAPI(tc.api))
			if !p.translator.SupportsPDF() {
				t.Fatal("translator must advertise PDF support")
			}
			if _, err := p.Chat(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			file := func(name string) map[string]any {
				f := map[string]any{"filename": name, "file_data": data}
				if tc.api == APIChatCompletions {
					return map[string]any{"type": "file", "file": f}
				}
				f["type"] = "input_file"
				return f
			}
			want := []any{
				map[string]any{"type": tc.textType, "text": "Read"},
				file("first.pdf"), file("document.pdf"),
				map[string]any{"type": tc.textType, "text": "Done"},
			}
			messages, ok := request[tc.field].([]any)
			if !ok || len(messages) != 1 {
				t.Fatalf("%s: unexpected messages %v", path, request[tc.field])
			}
			user, ok := messages[0].(map[string]any)
			if !ok || user["role"] != "user" {
				t.Fatalf("%s: unexpected user message %v", path, messages[0])
			}
			got := user["content"]
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: got %v, want %v", path, got, want)
			}
		})
	}
}
