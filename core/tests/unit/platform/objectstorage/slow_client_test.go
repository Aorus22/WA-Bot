package objectstorage_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wa-bot/internal/platform/httpx"
	objectstorage "wa-bot/internal/platform/objectstorage"
)

// A video player reads only as fast as it plays, and not at all while paused, so
// the server's timeouts must not cut the stream.
func TestServeObjectOutlivesServerTimeoutsForSlowClients(t *testing.T) {
	s, _ := newStore(t, 1<<20)
	// More than the socket buffers hold, so the server is still sending after the pause.
	data := randomBytes(32<<20, 7)
	ref := objectstorage.ObjectRef{AccountID: "628111", Key: "v.mp4"}
	if _, err := s.Put(context.Background(), ref, bytes.NewReader(data), objectstorage.PutOptions{ContentType: "video/mp4"}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(httpx.Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		objectstorage.ServeObject(w, r, s, ref)
	})))
	srv.Config.ReadTimeout = 300 * time.Millisecond
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make([]byte, 1<<20)
	if _, err := io.ReadFull(resp.Body, got); err != nil {
		t.Fatal(err)
	}
	time.Sleep(900 * time.Millisecond)
	rest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("stream cut after %d of %d bytes: %v", len(got)+len(rest), len(data), err)
	}
	if !bytes.Equal(append(got, rest...), data) {
		t.Fatal("content differs")
	}
}
