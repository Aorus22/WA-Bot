// Imports the legacy loose media folder into the per-account SQLite object
// storage the current backend uses. Source files are never deleted.
//
//	go run ./.scratch/migrate-media -account 6281234363620 -src <media dir>
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"wa-bot/internal/infrastructure/objectstorage"
)

var contentTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp",
	".gif": "image/gif", ".mp4": "video/mp4", ".pdf": "application/pdf", ".ogg": "audio/ogg",
	".opus": "audio/ogg", ".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav",
	".webm": "audio/webm", ".zip": "application/zip", ".txt": "text/plain",
}

func main() {
	account := flag.String("account", "", "WhatsApp phone number owning the media")
	src := flag.String("src", "", "legacy media folder to import")
	db := flag.String("db", "accounts/{account}/database/objectstorage.sqlite", "object storage path template")
	flag.Parse()
	if *account == "" || *src == "" {
		fmt.Fprintln(os.Stderr, "-account and -src are required")
		os.Exit(2)
	}

	wrapper, err := objectstorage.New(objectstorage.Config{
		Driver:            "sqlite",
		Bucket:            "wa-bot",
		SQLitePath:        *db,
		PendingSQLitePath: filepath.Join("tmp", "pending-objectstorage.sqlite"),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "open storage:", err)
		os.Exit(1)
	}
	defer wrapper.Close()

	scope, err := wrapper.Account(*account)
	if err != nil {
		fmt.Fprintln(os.Stderr, "account:", err)
		os.Exit(1)
	}
	ctx := context.Background()

	entries, err := os.ReadDir(*src)
	if err != nil {
		fmt.Fprintln(os.Stderr, "read source:", err)
		os.Exit(1)
	}

	var imported, skipped, failed int
	var totalBytes int64
	start := time.Now()
	for i, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		key := strings.TrimPrefix(filepath.ToSlash(name), "media/")
		if _, err := objectstorage.NormalizeKey(key); err != nil {
			fmt.Printf("SKIP invalid key %q: %v\n", name, err)
			skipped++
			continue
		}

		f, err := os.Open(filepath.Join(*src, name))
		if err != nil {
			fmt.Printf("FAIL open %s: %v\n", name, err)
			failed++
			continue
		}
		ct := contentTypes[strings.ToLower(path.Ext(key))]
		if ct == "" {
			ct = "application/octet-stream"
		}
		_, putErr := scope.Put(ctx, key, f, objectstorage.PutOptions{ContentType: ct})
		f.Close()
		if putErr != nil {
			fmt.Printf("FAIL put %s: %v\n", name, putErr)
			failed++
			continue
		}

		info, statErr := scope.Stat(ctx, key)
		if statErr != nil {
			fmt.Printf("FAIL verify %s: %v\n", name, statErr)
			failed++
			continue
		}
		imported++
		totalBytes += info.Size
		if imported%500 == 0 {
			fmt.Printf("... %d/%d files\n", i+1, len(entries))
		}
	}

	fmt.Printf("done: imported=%d skipped=%d failed=%d bytes=%d in %s\n",
		imported, skipped, failed, totalBytes, time.Since(start).Round(time.Second))
	if failed > 0 {
		os.Exit(1)
	}
}
