package system_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	waTypes "go.mau.fi/whatsmeow/types"

	mediamod "wa-bot/internal/modules/media"
	systemmod "wa-bot/internal/modules/system"
)

type localTestStorage struct {
	root string
}

func (s *localTestStorage) Save(_ context.Context, p string, r io.Reader) (string, error) {
	full := filepath.Join(s.root, filepath.Base(p))
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(full, data, 0o600); err != nil {
		return "", err
	}
	return "/media/" + filepath.Base(p), nil
}
func (s *localTestStorage) Get(_ context.Context, p string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(s.root, filepath.Base(p)))
}
func (s *localTestStorage) Delete(_ context.Context, p string) error {
	return os.Remove(filepath.Join(s.root, filepath.Base(p)))
}
func (s *localTestStorage) Exists(p string) bool {
	_, err := os.Stat(filepath.Join(s.root, filepath.Base(p)))
	return err == nil
}
func (s *localTestStorage) ServeMedia(w http.ResponseWriter, r *http.Request, p string) {
	full := filepath.Join(s.root, filepath.Base(p))
	data, err := os.ReadFile(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
}
func (s *localTestStorage) WorkFile(context.Context, string) (string, error) { return "", nil }
func (s *localTestStorage) WorkDir(context.Context, string) (string, error)  { return "", nil }
func (s *localTestStorage) WorkRoot() string                                 { return s.root }
func (s *localTestStorage) WorkSync(context.Context, string) error           { return nil }
func (s *localTestStorage) WorkFlush(context.Context) error                  { return nil }
func (s *localTestStorage) WorkTemp(string) (string, func(), error)          { return s.root, func() {}, nil }

func TestMuseAvatarProxyRedirectsToAPIMediaAndServesImage(t *testing.T) {
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
	}
	dir := t.TempDir()
	store := &localTestStorage{root: dir}
	filename := "muse_custom_abc123.png"
	if _, err := store.Save(context.Background(), filename, bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("save png: %v", err)
	}

	museAvatar := "/media/" + filename + "?v=2"
	sysMod := systemmod.NewModule(nil, nil, store, false)
	sysMod.Handler.SetBotAvatarResolver(func(_ context.Context, jid string) (string, bool) {
		if jid == waTypes.MuseJID.String() {
			return museAvatar, true
		}
		return "", false
	})
	mediaMod := mediamod.NewModule(store, nil)

	root := mux.NewRouter()
	api := root.PathPrefix("/api").Subrouter()
	sysMod.RegisterRoutes(api)
	mediaMod.RegisterRoutes(api, root)

	srv := httptest.NewServer(root)
	defer srv.Close()

	// Check raw redirect target is under /api/media/.
	noFollow := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := noFollow.Get(srv.URL + "/api/avatar/" + waTypes.MuseJID.String())
	if err != nil {
		t.Fatalf("avatar request: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/api/media/"+filename+"?v=2" {
		t.Fatalf("expected redirect to /api/media/%s?v=2, got %q", filename, loc)
	}

	// Follow redirect through the real router and confirm image bytes come back.
	resp2, err := srv.Client().Get(srv.URL + "/api/avatar/" + waTypes.MuseJID.String())
	if err != nil {
		t.Fatalf("follow redirect: %v", err)
	}
	body, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after redirect, got %d", resp2.StatusCode)
	}
	if !bytes.Equal(body, pngBytes) {
		t.Fatalf("unexpected image body length %d", len(body))
	}

	// Empty avatar returns 404 with Cache-Control: no-store.
	museAvatar = ""
	resp3, err := noFollow.Get(srv.URL + "/api/avatar/" + waTypes.MuseJID.String())
	if err != nil {
		t.Fatalf("empty avatar request: %v", err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for empty avatar, got %d", resp3.StatusCode)
	}
	if cc := resp3.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
}
