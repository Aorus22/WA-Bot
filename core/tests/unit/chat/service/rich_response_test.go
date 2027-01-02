package service_test

import (
	"encoding/json"
	"strings"
	"testing"

	waAICommon "go.mau.fi/whatsmeow/proto/waAICommon"
	waAICommonDeprecated "go.mau.fi/whatsmeow/proto/waAICommonDeprecated"
	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waTypes "go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	chatmodel "wa-bot/internal/modules/chat/model"
	chatsvc "wa-bot/internal/modules/chat/service"
)

func TestParseRichResponseDataAllPrimitivesAndSafety(t *testing.T) {
	payload := `{
		"response_id": "resp-1",
		"sections": [
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAIMarkdownTextUXPrimitive",
				"text": "Hello {{IE_0}}friend{{/IE_0}}!\n- item one\n- item two"
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAICodeUXPrimitive",
				"language": "go",
				"code_blocks": [{"content": "fmt.Println("}, {"content": "\"hi\")"}]
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenATableUXPrimitive",
				"rows": [
					{"is_header": true, "cells": ["Name", "Score"]},
					{"cells": ["", "10"], "markdown_cells": [{"text": "{{IE_1}}Alice{{/IE_1}}"}, {"text": ""}]}
				]
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAILatexUXPrimitive",
				"item": {"latex_expression": "E = mc^2"}
			}}},
			{"view_model": {"__typename": "GenAIGridLayoutViewModel", "primitives": [
				{
					"__typename": "GenAIImagePrimitive",
					"content_hash": "hash-1",
					"full_image": {"url": "https://example.invalid/full.jpg", "mime_type": "image/jpeg", "width": 800, "height": 600, "expiration_timestamp_ms": "1900000000000"},
					"preview_image": {"url": "https://example.invalid/prev.jpg", "mime_type": "image/jpeg", "width": 200, "height": 150}
				},
				{
					"__typename": "GenAIImaginePrimitive",
					"imagine_type": "IMAGINE",
					"media": {"url": "https://example.invalid/gen.png", "mime_type": "image/png", "width": 512, "height": 512},
					"status": {"status": "READY"}
				}
			]}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAISearchResultPrimitive",
				"search_engine": "web",
				"sources": [
					{"favicon": {"url": "https://www.google.com/s2/favicons?domain=example.com"}, "source_display_name": "Example Docs", "source_subtitle": "Guide", "source_url": "https://example.com/docs"},
					{"favicon": {"url": "https://www.google.com/s2/favicons?domain=evil.com"}, "source_display_name": "Bad JS", "source_url": "javascript:alert(1)"}
				]
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAIBotThinkingStatusPrimitive",
				"title": "Searching...",
				"is_in_progress": true
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAIDividerPrimitive",
				"type": "HORIZONTAL_LINE"
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAISpacerPrimitive",
				"spacing": 8
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAIFutureUnknownPrimitive",
				"foo": "bar"
			}}},
			{"view_model": {"__typename": "GenAISingleLayoutViewModel", "primitive": {
				"__typename": "GenAIMarkdownTextUXPrimitive",
				"text": "After unknown"
			}}}
		]
	}`

	parsed := chatsvc.ParseRichResponseData([]byte(payload), "muse", waTypes.EditTypeInner, 12345, false)
	if parsed.Meta.Assistant != "muse" || parsed.Meta.ResponseID != "resp-1" {
		t.Fatalf("unexpected meta header: %+v", parsed.Meta)
	}
	if !parsed.Meta.Streaming || parsed.Meta.Final || parsed.Meta.VersionTS != 12345 {
		t.Fatalf("unexpected stream flags: %+v", parsed.Meta)
	}

	wantTypes := []string{"markdown", "code", "table", "latex", "images", "sources", "status", "divider", "markdown"}
	if len(parsed.Meta.Blocks) != len(wantTypes) {
		t.Fatalf("got %d blocks (%+v), want %v", len(parsed.Meta.Blocks), parsed.Meta.Blocks, wantTypes)
	}
	for i, wt := range wantTypes {
		if parsed.Meta.Blocks[i].Type != wt {
			t.Fatalf("block[%d] = %q, want %q", i, parsed.Meta.Blocks[i].Type, wt)
		}
	}

	if parsed.Meta.Blocks[0].Text != "Hello friend!\n- item one\n- item two" {
		t.Fatalf("placeholder not cleaned: %q", parsed.Meta.Blocks[0].Text)
	}
	if parsed.Meta.Blocks[1].Language != "go" || parsed.Meta.Blocks[1].Code != "fmt.Println(\"hi\")" {
		t.Fatalf("unexpected code block: %+v", parsed.Meta.Blocks[1])
	}
	if len(parsed.Meta.Blocks[2].Rows) != 2 || parsed.Meta.Blocks[2].Rows[1].Cells[0] != "Alice" {
		t.Fatalf("unexpected table block: %+v", parsed.Meta.Blocks[2])
	}
	if parsed.Meta.Blocks[3].Latex != "E = mc^2" {
		t.Fatalf("unexpected latex block: %+v", parsed.Meta.Blocks[3])
	}
	if len(parsed.Meta.Blocks[4].Images) != 2 || len(parsed.Downloads) != 2 {
		t.Fatalf("unexpected images/downloads: %+v / %+v", parsed.Meta.Blocks[4].Images, parsed.Downloads)
	}
	if parsed.Meta.Blocks[4].Images[0].URL != "" || parsed.Meta.Blocks[4].Images[0].ExpiresAt != 1900000000000 {
		t.Fatalf("remote URL leaked or expiry lost: %+v", parsed.Meta.Blocks[4].Images[0])
	}
	if parsed.Downloads[0].BlockIndex != 4 || parsed.Downloads[0].ImageIndex != 0 || parsed.Downloads[1].ImageIndex != 1 {
		t.Fatalf("unexpected download indices: %+v", parsed.Downloads)
	}
	if len(parsed.Meta.Blocks[5].Sources) != 1 || parsed.Meta.Blocks[5].Sources[0].URL != "https://example.com/docs" {
		t.Fatalf("sources did not filter unsafe URL: %+v", parsed.Meta.Blocks[5].Sources)
	}
	if !strings.Contains(parsed.Content, "Hello friend!") || !strings.Contains(parsed.Content, "After unknown") {
		t.Fatalf("plain content missing readable text: %q", parsed.Content)
	}
	if strings.Contains(parsed.Content, "google.com") || strings.Contains(parsed.Content, "example.invalid") {
		t.Fatalf("plain content leaked remote/favicon URL: %q", parsed.Content)
	}

	// Final update overrides stale in-progress status block.
	final := chatsvc.ParseRichResponseData([]byte(payload), "muse", waTypes.EditTypeLast, 20000, false)
	if final.Meta.Streaming || !final.Meta.Final {
		t.Fatalf("expected final=true streaming=false, got %+v", final.Meta)
	}
}

func TestParseRichResponseMalformedAndEmptyFallback(t *testing.T) {
	malformed := chatsvc.ParseRichResponseData([]byte("{not valid json"), "meta_ai", "", 0, true)
	if malformed.Content != chatsvc.AIResponsePlaceholder {
		t.Fatalf("malformed content = %q, want placeholder", malformed.Content)
	}
	if len(malformed.Meta.Blocks) != 0 || malformed.Meta.Assistant != "meta_ai" {
		t.Fatalf("unexpected malformed meta: %+v", malformed.Meta)
	}

	empty := chatsvc.ParseRichResponseData([]byte(`{"response_id":"r","sections":[{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{"__typename":"GenAIUnknownOnly"}}}]}`), "", "", 0, true)
	if empty.Content != chatsvc.AIResponsePlaceholder || empty.Meta.Assistant != chatmodel.BotOther {
		t.Fatalf("empty content/assistant = %q / %q, want placeholder / other", empty.Content, empty.Meta.Assistant)
	}
}

func TestParseRichResponseJarvisEnvelopeImages(t *testing.T) {
	envelope := `{
		"envelope_version": 1,
		"file_metadata": {
			"sandbox://workspace/b.jpg": {
				"content_hash": "hash-b",
				"mime_type": "image/jpeg",
				"encrypted_media": {
					"direct_path": "/o1/b",
					"media_key_b64": "a2V5LWI=",
					"file_enc_sha256_b64": "ZW5jLWI=",
					"file_sha256_b64": "ZmlsZS1i",
					"file_length": 1234,
					"media_type": "image",
					"mime_type": "image/jpeg"
				}
			},
			"sandbox://workspace/a.png": {
				"content_hash": "hash-a",
				"mime_type": "image/png",
				"encrypted_media": {
					"direct_path": "/o1/a",
					"media_key_b64": "a2V5LWE=",
					"file_enc_sha256_b64": "ZW5jLWE=",
					"file_sha256_b64": "ZmlsZS1h",
					"file_length": 5678,
					"media_type": "image",
					"mime_type": "image/png"
				}
			},
			"sandbox://workspace/doc.pdf": {
				"content_hash": "hash-doc",
				"mime_type": "application/pdf",
				"encrypted_media": {
					"direct_path": "/o1/doc",
					"media_key_b64": "a2V5LWRvYw==",
					"file_enc_sha256_b64": "ZW5jLWRvYw==",
					"file_sha256_b64": "ZmlsZS1kb2M=",
					"media_type": "document",
					"mime_type": "application/pdf"
				}
			}
		},
		"stream_event_row": {
			"display_text": "Here you go:\n\n![First](sandbox://workspace/a.png)\n\n![Second](sandbox://workspace/b.jpg)"
		}
	}`
	payloadBytes, _ := json.Marshal(map[string]interface{}{
		"response_id": "jarvis-1",
		"sections": []interface{}{
			map[string]interface{}{
				"view_model": map[string]interface{}{
					"__typename": "GenAISingleLayoutViewModel",
					"primitive": map[string]interface{}{
						"__typename": "GenAIMarkdownTextUXPrimitive",
						"text":       "Here you go:",
					},
				},
			},
			map[string]interface{}{
				"view_model": map[string]interface{}{
					"__typename": "GenAISingleLayoutViewModel",
					"primitive": map[string]interface{}{
						"__typename": "GenAIMarkdownTextUXPrimitive",
						"text":       "Photo: \u2068Wallpaper\u2069",
					},
				},
			},
			map[string]interface{}{
				"view_model": map[string]interface{}{
					"__typename": "GenAISingleLayoutViewModel",
					"primitive": map[string]interface{}{
						"__typename": "GenAIMarkdownTextUXPrimitive",
						"text":       "Done!",
					},
				},
			},
			map[string]interface{}{
				"view_model": map[string]interface{}{
					"__typename": "GenAISingleLayoutViewModel",
					"primitive": map[string]interface{}{
						"__typename": "GenAIMarkdownTextUXPrimitive",
						"text":       "Media in this message can be viewed in \u2068WhatsApp\u2069 on a device that supports it.",
					},
				},
			},
		},
		"passthrough_payload": map[string]interface{}{
			"__typename":              "XMSGGenAIJarvisPayload",
			"envelope_schema_version": "1",
			"jarvis_envelope":         envelope,
		},
	})

	parsed := chatsvc.ParseRichResponseData(payloadBytes, "muse", waTypes.EditTypeLast, 1000, false)
	if len(parsed.Meta.Blocks) != 3 {
		t.Fatalf("expected 3 blocks (markdown, images, markdown), got %d: %+v", len(parsed.Meta.Blocks), parsed.Meta.Blocks)
	}
	if parsed.Meta.Blocks[0].Type != "markdown" || parsed.Meta.Blocks[1].Type != "images" || parsed.Meta.Blocks[2].Type != "markdown" {
		t.Fatalf("unexpected block order: %+v", parsed.Meta.Blocks)
	}
	if len(parsed.Downloads) != 2 {
		t.Fatalf("expected 2 image downloads, got %d", len(parsed.Downloads))
	}
	if parsed.Downloads[0].Encrypted == nil || parsed.Downloads[0].Encrypted.DirectPath != "/o1/a" || parsed.Downloads[1].Encrypted.DirectPath != "/o1/b" {
		t.Fatalf("expected display_text order (a then b), got %+v", parsed.Downloads)
	}
	if parsed.Downloads[0].BlockIndex != 1 || parsed.Downloads[1].BlockIndex != 1 {
		t.Fatalf("expected downloads pointing at block 1, got %+v", parsed.Downloads)
	}
	if strings.Contains(parsed.Content, "Media in this message") || strings.Contains(parsed.Content, "a2V5LWE=") {
		t.Fatalf("boilerplate or key leaked into content: %q", parsed.Content)
	}
}

func TestParseRichResponseSubmessagesAndImagineGenerating(t *testing.T) {
	msg := &waE2E.AIRichResponseMessage{
		Submessages: []*waAICommonDeprecated.AIRichResponseSubMessage{
			{MessageText: proto.String("Legacy {{IE_0}}answer{{/IE_0}}")},
		},
	}
	parsed := chatsvc.ParseRichResponse(msg, chatsvc.ParseRichResponseOptions{Assistant: "meta_ai", ForceComplete: true})
	if parsed.Content != "Legacy answer" {
		t.Fatalf("submessage fallback = %q", parsed.Content)
	}

	gen := chatsvc.ParseRichResponseData([]byte(`{
		"sections":[{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{
			"__typename":"GenAIImaginePrimitive",
			"imagine_type":"IMAGINE",
			"status":{"status":"GENERATING","update_text":"Creating image"}
		}}}]
	}`), "muse", "", 10, false)
	if !gen.Meta.Streaming {
		t.Fatalf("expected GENERATING imagine to set streaming=true")
	}
	if gen.Content != "[Generating image...]" {
		t.Fatalf("generating content = %q", gen.Content)
	}
}

func TestExtractRichResponseUnwrapsEditAndBotForwarded(t *testing.T) {
	inner := &waE2E.AIRichResponseMessage{
		UnifiedResponse: &waAICommon.AIRichResponseUnifiedResponse{
			Data: []byte(`{"response_id":"x","sections":[{"view_model":{"__typename":"GenAISingleLayoutViewModel","primitive":{"__typename":"GenAIMarkdownTextUXPrimitive","text":"hi"}}}]}`),
		},
	}
	editWrapped := &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{
			Type:          waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
			Key:           &waCommon.MessageKey{ID: proto.String("target-1")},
			TimestampMS:   proto.Int64(999),
			EditedMessage: &waE2E.Message{RichResponseMessage: inner},
		},
	}
	ex := chatsvc.ExtractRichResponse(editWrapped)
	if ex == nil || !ex.IsEdit || ex.TargetID != "target-1" || ex.EditedAtMs != 999 {
		t.Fatalf("unexpected edit extraction: %+v", ex)
	}

	fwdWrapped := &waE2E.Message{
		BotForwardedMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{RichResponseMessage: inner},
		},
	}
	exFwd := chatsvc.ExtractRichResponse(fwdWrapped)
	if exFwd == nil || exFwd.IsEdit || exFwd.Response == nil {
		t.Fatalf("expected botForwardedMessage extraction, got %+v", exFwd)
	}
}

func TestBotDisplayName(t *testing.T) {
	if got := chatmodel.BotDisplayName(waTypes.MuseJID.String()); got != "Muse" {
		t.Fatalf("Muse = %q", got)
	}
	if got := chatmodel.BotDisplayName(waTypes.NewMetaAIJID.String()); got != "Meta AI" {
		t.Fatalf("NewMetaAI = %q", got)
	}
	if got := chatmodel.BotDisplayName(waTypes.MetaAIJID.String()); got != "Meta AI" {
		t.Fatalf("Legacy MetaAI = %q", got)
	}
	if got := chatmodel.BotDisplayName("62812345@s.whatsapp.net"); got != "" {
		t.Fatalf("human = %q, want empty", got)
	}
	if got := chatmodel.BotKind(waTypes.MuseJID.String()); got != chatmodel.BotMuse {
		t.Fatalf("BotKind(Muse) = %q", got)
	}
	if got := chatmodel.BotKind(waTypes.NewMetaAIJID.String()); got != chatmodel.BotMetaAI {
		t.Fatalf("BotKind(NewMetaAI) = %q", got)
	}
	if got := chatmodel.BotKind(waTypes.MetaAIJID.String()); got != chatmodel.BotMetaAI {
		t.Fatalf("BotKind(MetaAI) = %q", got)
	}
	if got := chatmodel.BotKind("13135550099@s.whatsapp.net"); got != chatmodel.BotOther {
		t.Fatalf("BotKind(other bot) = %q, want other", got)
	}
	if got := chatmodel.BotKind("62812345@s.whatsapp.net"); got != "" {
		t.Fatalf("BotKind(human) = %q, want empty", got)
	}
	bots := chatmodel.InlineMentionBots()
	if len(bots) != 1 || bots[0].Bot != chatmodel.BotMetaAI || bots[0].Name != "Meta AI" || bots[0].JID != waTypes.NewMetaAIJID.String() {
		t.Fatalf("unexpected InlineMentionBots: %+v", bots)
	}
}

func TestJarvisAudioEdit(t *testing.T) {
	for _, valid := range []bool{true, false} {
		key := strings.Repeat("A", 43) + "="
		if !valid {
			key = "bad"
		}
		envelope, _ := json.Marshal(map[string]any{"file_metadata": map[string]any{"sandbox://workspace/test.mp3": map[string]any{"encrypted_media": map[string]any{
			"media_type": "audio", "mime_type": "audio/mpeg", "direct_path": "/v/test", "file_length": 123,
			"media_key_b64": key, "file_enc_sha256_b64": key, "file_sha256_b64": key,
		}}}})
		section := func(text string) any {
			return map[string]any{"view_model": map[string]any{"primitive": map[string]string{"__typename": "GenAIMarkdownTextUXPrimitive", "text": text}}}
		}
		fallback := "Media in this message can be viewed in WhatsApp on a device that supports it."
		data, _ := json.Marshal(map[string]any{"sections": []any{section("Hello"), section("Audio: Test"), section(fallback)}, "passthrough_payload": map[string]string{"jarvis_envelope": string(envelope)}})
		msg := &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: &waE2E.Message{RichResponseMessage: &waE2E.AIRichResponseMessage{UnifiedResponse: &waAICommon.AIRichResponseUnifiedResponse{Data: data}}}}}
		rich := chatsvc.ExtractRichResponse(msg)
		parsed := chatsvc.ParseRichResponse(rich.Response, chatsvc.ParseRichResponseOptions{AudioURL: "/chats/test/messages/id/media"})
		if !valid {
			if parsed.Audio != nil || parsed.Meta.AudioURL != "" || !strings.Contains(parsed.Content, fallback) {
				t.Fatal("invalid audio must retain fallback")
			}
			continue
		}
		if parsed.Audio.GetFileLength() != 123 || parsed.Audio.GetMimetype() != "audio/mpeg" || parsed.Meta.AudioURL == "" || !strings.Contains(parsed.Content, "Hello") || !strings.Contains(parsed.Content, "Audio: Test") || strings.Contains(parsed.Content, fallback) {
			t.Fatalf("unexpected audio response: %q", parsed.Content)
		}
		encoded, _ := json.Marshal(parsed.Meta)
		if strings.Contains(string(encoded), key) {
			t.Fatal("media key exposed in metadata")
		}
	}
}
