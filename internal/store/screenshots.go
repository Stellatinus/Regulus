package store

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/CodexCircle/Regulus/internal/publicnet"
)

const (
	// MaxAppScreenshots caps how many screenshots are served per app (ENG-6).
	MaxAppScreenshots = 6
	// MaxScreenshotBytes caps each screenshot download at 2 MiB (ENG-6).
	MaxScreenshotBytes = 2 << 20
	// maxCachedScreenshotBytes caps total memory used by cached screenshots (ENG-6).
	maxCachedScreenshotBytes = 32 << 20
	// screenshotWait and maxScreenshotHops bound one download.
	screenshotWait    = 10 * time.Second
	maxScreenshotHops = 3
)

// Why a screenshot is not served.
var (
	ErrScreenshotInvalid  = errors.New("screenshot is missing a valid sha256 or url")
	ErrScreenshotTooLarge = errors.New("screenshot exceeds maximum size")
	ErrScreenshotMismatch = errors.New("screenshot sha256 mismatch")
	ErrScreenshotType     = errors.New("screenshot is not a supported image type")
)

// hash is the screenshot's SHA-256 in lower-case hex, or empty when the index
// gives none that could verify it.
func (s AppScreenshot) hash() string {
	h := strings.ToLower(strings.TrimSpace(s.SHA256))
	if b, err := hex.DecodeString(h); err != nil || len(b) != sha256.Size {
		return ""
	}
	return h
}

// VerifiedScreenshot is a hub-verified screenshot ready to serve from the hub's
// own origin (SEC-8, SEC-11, SEC-13).
type VerifiedScreenshot struct {
	Index       int
	ContentType string
	Data        []byte
	Caption     Text
}

// ScreenshotCache fetches, verifies by SHA-256, and caches app screenshots on
// the hub so the browser never makes third-party requests (#906, SEC-13).
type ScreenshotCache struct {
	Client    *http.Client
	AllowHTTP bool // tests only

	mu         sync.Mutex
	entries    map[string]VerifiedScreenshot
	totalBytes int
}

// NewScreenshotCache creates a bounded ScreenshotCache. A nil client, the only
// one production passes, reaches public https addresses only (publicnet).
func NewScreenshotCache(client *http.Client) *ScreenshotCache {
	if client == nil {
		client = publicnet.Client(screenshotWait, maxScreenshotHops)
	}
	return &ScreenshotCache{
		Client:  client,
		entries: make(map[string]VerifiedScreenshot),
	}
}

// Get fetches (or returns cached) screenshot idx for appID, verifying the
// exact downloaded bytes against ss.SHA256 before returning (SEC-8).
func (c *ScreenshotCache) Get(ctx context.Context, appID string, idx int, ss AppScreenshot) (VerifiedScreenshot, error) {
	if idx < 0 || idx >= MaxAppScreenshots {
		return VerifiedScreenshot{}, ErrScreenshotInvalid
	}
	hashHex := ss.hash()
	allowed := strings.HasPrefix(ss.URL, "https://") || (c.AllowHTTP && strings.HasPrefix(ss.URL, "http://"))
	if hashHex == "" || !allowed {
		return VerifiedScreenshot{}, ErrScreenshotInvalid
	}

	cacheKey := fmt.Sprintf("%s#%d#%s", appID, idx, hashHex)
	c.mu.Lock()
	if cached, ok := c.entries[cacheKey]; ok {
		c.mu.Unlock()
		return cached, nil
	}
	c.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ss.URL, nil)
	if err != nil {
		return VerifiedScreenshot{}, err
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return VerifiedScreenshot{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return VerifiedScreenshot{}, fmt.Errorf("screenshot fetch: %s", resp.Status)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxScreenshotBytes+1))
	if err != nil {
		return VerifiedScreenshot{}, err
	}
	if len(raw) > MaxScreenshotBytes {
		return VerifiedScreenshot{}, ErrScreenshotTooLarge
	}

	sum := sha256.Sum256(raw)
	gotHex := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(gotHex), []byte(hashHex)) != 1 {
		return VerifiedScreenshot{}, ErrScreenshotMismatch
	}

	ct := http.DetectContentType(raw)
	switch ct {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return VerifiedScreenshot{}, ErrScreenshotType
	}

	vs := VerifiedScreenshot{
		Index:       idx,
		ContentType: ct,
		Data:        raw,
		Caption:     ss.Caption,
	}

	// Over the cap the newcomer is not kept; what is cached stays (ENG-6).
	c.mu.Lock()
	if _, ok := c.entries[cacheKey]; !ok && c.totalBytes+len(raw) <= maxCachedScreenshotBytes {
		c.entries[cacheKey] = vs
		c.totalBytes += len(raw)
	}
	c.mu.Unlock()

	return vs, nil
}
