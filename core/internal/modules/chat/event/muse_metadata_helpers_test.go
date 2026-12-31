package event

import (
	"bytes"
	"encoding/json"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
)

func TestIsAllowedWhatsAppURL(t *testing.T) {
	allowed := []string{
		"https://mmg.whatsapp.net/v/t62/pic.webp",
		"https://static.cdn.whatsapp.net/img.png",
		"https://mmg.whatsapp.net:443/path",
	}
	for _, u := range allowed {
		if !isAllowedWhatsAppURL(u) {
			t.Errorf("expected allowed: %s", u)
		}
	}
	blocked := []string{
		"",
		"http://mmg.whatsapp.net/pic.png",
		"https://whatsapp.net/pic.png",
		"https://whatsapp.net.evil.example/pic.png",
		"https://evil.example/pic.png",
		"https://user:pass@mmg.whatsapp.net/pic.png",
		"https://mmg.whatsapp.net:8443/pic.png",
		"javascript:alert(1)",
	}
	for _, u := range blocked {
		if isAllowedWhatsAppURL(u) {
			t.Errorf("expected blocked: %s", u)
		}
	}
}

func TestIsSafeAvatarImage(t *testing.T) {
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
	}
	if ext, ok := isSafeAvatarImage("image/png", pngBytes); !ok || ext != ".png" {
		t.Fatalf("expected valid .png, got ext=%q ok=%v", ext, ok)
	}
	if _, ok := isSafeAvatarImage("image/svg+xml", []byte("<svg></svg>")); ok {
		t.Fatal("svg must be rejected")
	}
	if _, ok := isSafeAvatarImage("image/png", []byte("<html><body>hi</body></html>")); ok {
		t.Fatal("html disguised as png must be rejected")
	}
	if _, ok := isSafeAvatarImage("image/png", nil); ok {
		t.Fatal("empty payload must be rejected")
	}
	tooBig := bytes.Repeat([]byte{0x89, 0x50, 0x4e, 0x47}, (maxMuseAvatarBytes/4)+2)
	if _, ok := isSafeAvatarImage("image/png", tooBig); ok {
		t.Fatal("oversized image must be rejected")
	}
}

func TestInspectABPropsNode(t *testing.T) {
	node := &waBinary.Node{
		Tag: "iq",
		Attrs: waBinary.Attrs{
			"type": "result",
		},
		Content: []waBinary.Node{
			{
				Tag: "props",
				Content: []waBinary.Node{
					{
						Tag: "prop",
						Attrs: waBinary.Attrs{
							"config_code":  "99999",
							"config_value": "secret-other-value",
						},
					},
					{
						Tag: "prop",
						Attrs: waBinary.Attrs{
							"config_code":  "26190",
							"config_value": `{"name":"SynthMuse","profile_thumb":"https://mmg.whatsapp.net/default.webp"}`,
						},
					},
				},
			},
		},
	}
	nodes, attrs, found, profile := inspectABPropsNode(node)
	if !found {
		t.Fatal("expected prop 26190 to be found")
	}
	if profile.Name != "SynthMuse" || profile.ProfileThumb != "https://mmg.whatsapp.net/default.webp" {
		t.Fatalf("unexpected profile: %+v", profile)
	}
	for _, n := range nodes {
		if n == "secret-other-value" {
			t.Fatal("unrelated prop value leaked into nodeNames")
		}
	}
	for _, a := range attrs {
		if a == "secret-other-value" {
			t.Fatal("unrelated prop value leaked into attrNames")
		}
	}
}

func TestBuildBootstrapRequestOmitsHitlAndAcceptsEncoding(t *testing.T) {
	raw := buildBootstrapRequest()
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("invalid bootstrap JSON: %v", err)
	}
	if _, hasEnc := decoded["accepts_encoding"]; hasEnc {
		t.Fatal("bootstrap request must not offer accepts_encoding")
	}
	payload := decoded["payload"].(map[string]interface{})
	params := payload["params"].(map[string]interface{})
	sections := params["sections"].([]interface{})
	if len(sections) != 3 || sections[0] != "agent.status" || sections[1] != "identity.updated" || sections[2] != "hitl.snapshot" {
		t.Fatalf("unexpected bootstrap sections: %v", sections)
	}
}

func TestIsEmptyHatchIdentity(t *testing.T) {
	blank := "   "
	if !isEmptyHatchIdentity(&hatchIdentityPayload{}) {
		t.Fatal("empty struct must be empty")
	}
	if !isEmptyHatchIdentity(&hatchIdentityPayload{Name: &blank}) {
		t.Fatal("blank name without avatar must be empty")
	}
	if isEmptyHatchIdentity(&hatchIdentityPayload{Name: &blank, Avatar: &hatchIdentityAvatar{SecureImage: &hatchMedia{}}}) {
		t.Fatal("blank name with secure_image must NOT be empty")
	}
}

func TestSelectMuseVideoVariantAndSafety(t *testing.T) {
	raws := []json.RawMessage{
		json.RawMessage(`{"variant":"thinking","media":{"media_type":"video","direct_path":"/v/thinking","media_key_b64":"a2V5","mime_type":"video/mp4"}}`),
		json.RawMessage(`{"variant":"bad_host","media":{"media_type":"video","url":"https://evil.example/v.mp4","mime_type":"video/mp4"}}`),
		json.RawMessage(`{"variant":"idle_loop","media":{"media_type":"video","direct_path":"/v/idle","media_key_b64":"a2V5","mime_type":"video/mp4"}}`),
	}
	variant, media := selectMuseVideoVariant(raws)
	if variant != "idle_loop" || media == nil || media.DirectPath != "/v/idle" {
		t.Fatalf("expected idle_loop variant, got variant=%q media=%+v", variant, media)
	}

	mp4 := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0x00, 0x00}
	if kind, ok := isSafeAvatarVideo("video/mp4", mp4); !ok || kind != "mp4" {
		t.Fatalf("expected mp4, got kind=%q ok=%v", kind, ok)
	}
	webp := []byte{'R', 'I', 'F', 'F', 0x10, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P'}
	if kind, ok := isSafeAvatarVideo("image/webp", webp); !ok || kind != "webp" {
		t.Fatalf("expected webp, got kind=%q ok=%v", kind, ok)
	}
	gif := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00")
	if kind, ok := isSafeAvatarVideo("image/gif", gif); !ok || kind != "gif" {
		t.Fatalf("expected gif, got kind=%q ok=%v", kind, ok)
	}
	if _, ok := isSafeAvatarVideo("video/mp4", []byte("<html>not a video</html>")); ok {
		t.Fatal("html disguised as video must be rejected")
	}
}
