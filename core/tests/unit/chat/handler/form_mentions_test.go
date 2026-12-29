package handler_test

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"reflect"
	"testing"

	"wa-bot/internal/modules/chat/handler"
)

func TestParseFormMentions(t *testing.T) {
	t.Run("json array", func(t *testing.T) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("mentions", `["123@lid"," 456@s.whatsapp.net ",""]`)
		_ = w.Close()

		req := httptest.NewRequest("POST", "/api/send-media", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if err := req.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}

		got := handler.ParseFormMentions(req)
		want := []string{"123@lid", "456@s.whatsapp.net"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("repeated fields", func(t *testing.T) {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("mentions", "123@lid")
		_ = w.WriteField("mentions", "789@bot")
		_ = w.WriteField("mentions", "   ")
		_ = w.Close()

		req := httptest.NewRequest("POST", "/api/send-media", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if err := req.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}

		got := handler.ParseFormMentions(req)
		want := []string{"123@lid", "789@bot"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("empty", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/send-media", nil)
		if got := handler.ParseFormMentions(req); len(got) != 0 {
			t.Fatalf("got %v, want empty", got)
		}
	})
}
