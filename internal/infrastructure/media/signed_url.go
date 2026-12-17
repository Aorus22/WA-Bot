package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const DefaultSignedMediaTTL = 10 * time.Minute

// SignedMediaSecret returns the HMAC secret for signed public media URLs.
// Prefers MEDIA_SIGN_SECRET and falls back to API_SECRET.
func SignedMediaSecret() string {
	if s := strings.TrimSpace(os.Getenv("MEDIA_SIGN_SECRET")); s != "" {
		return s
	}
	return strings.TrimSpace(os.Getenv("API_SECRET"))
}

// PublicBaseURL returns the configured public base URL (without trailing slash).
func PublicBaseURL() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/")
}

// NormalizeMediaKey strips /api/media/, /media/, /public/media/ prefixes and rejects path traversal.
func NormalizeMediaKey(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '?'); idx >= 0 {
		s = s[:idx]
	}
	if decoded, err := url.PathUnescape(s); err == nil {
		s = decoded
	}
	for _, prefix := range []string{"/api/media/", "api/media/", "/public/media/", "public/media/", "/media/", "media/"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimPrefix(s, prefix)
			break
		}
	}
	s = strings.TrimLeft(s, "/")
	if s == "" {
		return "", errors.New("empty media key")
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." || seg == "." || strings.ContainsRune(seg, '\\') || strings.ContainsRune(seg, 0) {
			return "", errors.New("invalid media key")
		}
	}
	return s, nil
}

func computeMediaSig(secret, key string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(key))
	_, _ = mac.Write([]byte("|"))
	_, _ = mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

func escapePathSegments(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// SignMediaPath signs a stored media key/URL into a time-limited public URL.
// Uses PUBLIC_BASE_URL when configured, otherwise returns a relative /public/media/... path.
func SignMediaPath(mediaPath string, ttl time.Duration) (string, error) {
	return SignMediaPathAt(mediaPath, ttl, time.Now())
}

// SignMediaPathAt signs a media key relative to a caller-supplied timestamp (for tests).
func SignMediaPathAt(mediaPath string, ttl time.Duration, now time.Time) (string, error) {
	secret := SignedMediaSecret()
	if secret == "" {
		return "", errors.New("MEDIA_SIGN_SECRET or API_SECRET is not configured")
	}
	key, err := NormalizeMediaKey(mediaPath)
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = DefaultSignedMediaTTL
	}
	exp := now.Add(ttl).Unix()
	sig := computeMediaSig(secret, key, exp)
	rel := fmt.Sprintf("/public/media/%s?exp=%d&sig=%s", escapePathSegments(key), exp, sig)
	if base := PublicBaseURL(); base != "" {
		return base + rel, nil
	}
	return rel, nil
}

// VerifySignedMedia validates exp and HMAC sig for a public media request path.
// Returns the normalized object-storage key when valid.
func VerifySignedMedia(rawPath, expStr, sig string, now time.Time) (string, bool) {
	secret := SignedMediaSecret()
	if secret == "" {
		return "", false
	}
	key, err := NormalizeMediaKey(rawPath)
	if err != nil {
		return "", false
	}
	exp, err := strconv.ParseInt(strings.TrimSpace(expStr), 10, 64)
	if err != nil || exp <= 0 || now.Unix() > exp {
		return "", false
	}
	sig = strings.ToLower(strings.TrimSpace(sig))
	if sig == "" {
		return "", false
	}
	expected := computeMediaSig(secret, key, exp)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return "", false
	}
	return key, true
}
