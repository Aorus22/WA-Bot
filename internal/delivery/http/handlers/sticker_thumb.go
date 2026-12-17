package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	stickerThumbSize       = 96
	stickerThumbMaxFrames  = 48
	stickerThumbCacheVer   = "v1_96"
	stickerThumbMaxWorkers = 4
)

var (
	stickerThumbSem   = make(chan struct{}, stickerThumbMaxWorkers)
	stickerThumbMu    sync.Mutex
	stickerThumbLocks = make(map[string]*sync.Mutex)

	ffmpegOnce sync.Once
	ffmpegPath string
)

func getFFmpegPath() string {
	ffmpegOnce.Do(func() {
		p, err := exec.LookPath("ffmpeg")
		if err == nil {
			ffmpegPath = p
		}
	})
	return ffmpegPath
}

func stickerThumbCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "wa-bot", "sticker_thumbs")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func stickerThumbLock(key string) *sync.Mutex {
	stickerThumbMu.Lock()
	defer stickerThumbMu.Unlock()
	m, ok := stickerThumbLocks[key]
	if !ok {
		m = &sync.Mutex{}
		stickerThumbLocks[key] = m
	}
	return m
}

func normalizeStickerMediaKey(rawURL string) string {
	key := strings.TrimSpace(rawURL)
	key = strings.TrimPrefix(key, "/api/media/")
	key = strings.TrimPrefix(key, "/media/")
	key = strings.TrimPrefix(key, "/")
	if key == "" || strings.Contains(key, "..") || strings.ContainsRune(key, '\\') {
		return ""
	}
	return key
}

func stickerThumbPath(key string) string {
	sum := sha256.Sum256([]byte(stickerThumbCacheVer + ":" + key))
	name := hex.EncodeToString(sum[:16]) + ".webp"
	return filepath.Join(stickerThumbCacheDir(), name)
}

func isAnimatedWebP(data []byte) bool {
	if len(data) < 20 {
		return false
	}
	limit := len(data)
	if limit > 256 {
		limit = 256
	}
	return bytes.Contains(data[:limit], []byte("ANIM"))
}

// ensureStickerThumb generates (if needed) and returns the cached thumbnail path.
// If thumbnail generation is skipped or unavailable, it returns ("", rawBytes, nil)
// so the caller can serve rawBytes directly.
func (sh *StickerHandler) ensureStickerThumb(ctx context.Context, key string) (string, []byte, error) {
	cachePath := stickerThumbPath(key)
	if info, err := os.Stat(cachePath); err == nil && info.Size() > 0 {
		return cachePath, nil, nil
	}

	lock := stickerThumbLock(key)
	lock.Lock()
	defer lock.Unlock()

	if info, err := os.Stat(cachePath); err == nil && info.Size() > 0 {
		return cachePath, nil, nil
	}

	reader, err := sh.handler.storage.Get(ctx, key)
	if err != nil {
		return "", nil, err
	}
	data, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if readErr != nil {
		return "", nil, readErr
	}

	animated := isAnimatedWebP(data)
	// Small static stickers already decode in <2ms; no transcoding needed.
	if !animated && len(data) <= 64*1024 {
		return "", data, nil
	}

	ff := getFFmpegPath()
	if ff == "" {
		return "", data, nil
	}

	select {
	case stickerThumbSem <- struct{}{}:
		defer func() { <-stickerThumbSem }()
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}

	dir := stickerThumbCacheDir()
	inFile, err := os.CreateTemp(dir, "in-*.webp")
	if err != nil {
		return "", data, nil
	}
	inPath := inFile.Name()
	defer os.Remove(inPath)
	if _, err := inFile.Write(data); err != nil {
		_ = inFile.Close()
		return "", data, nil
	}
	_ = inFile.Close()

	outTmp := strings.TrimSuffix(cachePath, ".webp") + ".tmp.webp"
	defer os.Remove(outTmp)

	var args []string
	if animated {
		args = []string{
			"-y", "-v", "error",
			"-i", inPath,
			"-vf", "fps=12,scale=96:96:force_original_aspect_ratio=decrease",
			"-frames:v", "48",
			"-vcodec", "libwebp_anim",
			"-lossless", "0",
			"-q:v", "55",
			"-compression_level", "1",
			"-loop", "0",
			"-an",
			"-f", "webp",
			outTmp,
		}
	} else {
		args = []string{
			"-y", "-v", "error",
			"-i", inPath,
			"-vf", "scale=96:96:force_original_aspect_ratio=decrease",
			"-vcodec", "libwebp",
			"-lossless", "0",
			"-q:v", "70",
			"-compression_level", "1",
			"-an",
			"-f", "webp",
			outTmp,
		}
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, ff, args...)
	if err := cmd.Run(); err != nil {
		return "", data, nil
	}
	if info, err := os.Stat(outTmp); err != nil || info.Size() == 0 {
		return "", data, nil
	}
	if err := os.Rename(outTmp, cachePath); err != nil {
		return "", data, nil
	}
	return cachePath, nil, nil
}

// warmStickerThumbs pre-generates thumbnails for the first N stickers in the background
// so switching tabs in the desktop sticker picker hits the disk cache immediately.
func (sh *StickerHandler) warmStickerThumbs(stickers []map[string]interface{}, maxCount int) {
	if sh.handler.storage == nil || getFFmpegPath() == "" || len(stickers) == 0 {
		return
	}
	limit := len(stickers)
	if maxCount > 0 && limit > maxCount {
		limit = maxCount
	}
	keys := make([]string, 0, limit)
	for i := 0; i < limit; i++ {
		if mediaURL, ok := stickers[i]["mediaUrl"].(string); ok {
			if key := normalizeStickerMediaKey(mediaURL); key != "" {
				keys = append(keys, key)
			}
		}
	}
	if len(keys) == 0 {
		return
	}
	go func() {
		ctx := context.Background()
		for _, key := range keys {
			_, _, _ = sh.ensureStickerThumb(ctx, key)
		}
	}()
}

// GetStickerThumb serves a compact 96x96 (animated or static) WebP thumbnail for the
// sticker picker so desktop clients do not have to CPU-decode 512x512x100-frame WebPs.
func (sh *StickerHandler) GetStickerThumb(w http.ResponseWriter, r *http.Request) {
	if sh.handler.storage == nil {
		http.Error(w, "Storage not configured", http.StatusInternalServerError)
		return
	}
	key := normalizeStickerMediaKey(r.URL.Query().Get("url"))
	if key == "" {
		http.Error(w, "Invalid sticker url", http.StatusBadRequest)
		return
	}

	cachePath, rawData, err := sh.ensureStickerThumb(r.Context(), key)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if cachePath != "" {
		http.ServeFile(w, r, cachePath)
		return
	}
	_, _ = w.Write(rawData)
}
