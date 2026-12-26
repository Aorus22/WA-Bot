package objectstorage_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"path/filepath"
	"testing"

	objectstorage "wa-bot/internal/platform/objectstorage"
)

func TestDiskFullLeavesExistingObjectsIntact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota.sqlite")
	s, err := objectstorage.OpenSQLite(objectstorage.SQLiteOptions{Path: path, ChunkSize: 4096})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	keep := randomBytes(20000, 1)
	if _, err := s.Put(ctx, ref("a1", "keep.bin"), bytes.NewReader(keep), objectstorage.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	// Measure page count and reopen with a tight page limit.
	raw := openRawSQLite(t, path)
	var pages int
	_ = raw.QueryRow(`PRAGMA page_count`).Scan(&pages)
	_ = raw.Close()

	s2, err := objectstorage.OpenSQLite(objectstorage.SQLiteOptions{Path: path, ChunkSize: 4096, MaxPages: pages + 8})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	_, err = s2.Put(ctx, ref("a1", "too-big.bin"), bytes.NewReader(randomBytes(1<<20, 2)), objectstorage.PutOptions{})
	if !errors.Is(err, objectstorage.ErrUnavailable) {
		t.Fatalf("full disk should map to ErrUnavailable, got %v", err)
	}
	if ok, _ := s2.Exists(ctx, ref("a1", "too-big.bin")); ok {
		t.Fatal("a failed upload is visible")
	}
	if got := readAll(t, s2, ref("a1", "keep.bin"), objectstorage.GetOptions{}); !bytes.Equal(got, keep) {
		t.Fatal("existing object damaged")
	}
	assertNoOrphans(t, s2)
}

func TestGatewayRejectsTamperedRequests(t *testing.T) {
	env := startGateway(t)
	c := env.client(testAccessKey, testSecret)
	ctx := context.Background()
	ps := s3.NewPresignClient(c)

	signed, err := ps.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(objectstorage.DefaultBucket), Key: aws.String(s3Prefix + "t/x.txt")})
	if err != nil {
		t.Fatal(err)
	}
	// Moving a presigned URL to another key.
	moved := strings.Replace(signed.URL, "t/x.txt", "t/y.txt", 1)
	req, _ := http.NewRequest(http.MethodPut, moved, strings.NewReader("evil"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("relocated presigned URL got %d", resp.StatusCode)
	}

	// A header-signed request whose declared payload hash does not match the body.
	req, _ = http.NewRequest(http.MethodPut, env.url+"/"+objectstorage.DefaultBucket+"/"+s3Prefix+"t/z.txt", strings.NewReader("tampered body"))
	hash, err := signRequest(req, "original body")
	if err != nil {
		t.Fatal(err)
	}
	_ = hash
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("a body that does not match the signed payload hash was accepted")
	}
	if ok, _ := env.store.Exists(ctx, ref("628111", "t/z.txt")); ok {
		t.Fatal("tampered body was stored")
	}
}
