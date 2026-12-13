// Package artwork downloads poster, fanart, clearlogo, and banner images for media items.
package artwork

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kzeedev/metanfo"
)

const (
	defaultMaxBytes  int64 = 25 << 20 // 25 MB
	defaultUserAgent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// Option configures a Downloader created by New.
type Option func(*Downloader)

// Downloader fetches media artwork files concurrently with size limits and extension detection.
type Downloader struct {
	httpClient *http.Client
	maxBytes   int64
	userAgent  string
}

// Result holds the local file paths of artworks saved by Download or DownloadPrefixed.
type Result struct {
	Poster    string
	Fanart    string
	ClearLogo string
	Banner    string
}

// New creates a Downloader with default HTTP, size limit, and user-agent settings.
func New(opts ...Option) *Downloader {
	d := &Downloader{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		maxBytes:  defaultMaxBytes,
		userAgent: defaultUserAgent,
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

// WithHTTPClient sets the HTTP client used to download artwork files.
func WithHTTPClient(hc *http.Client) Option {
	return func(d *Downloader) {
		if hc != nil {
			d.httpClient = hc
		}
	}
}

// WithMaxBytes sets the maximum allowed size in bytes per downloaded artwork file.
func WithMaxBytes(n int64) Option {
	return func(d *Downloader) {
		if n > 0 {
			d.maxBytes = n
		}
	}
}

// WithUserAgent sets the User-Agent header sent with artwork download requests.
func WithUserAgent(ua string) Option {
	return func(d *Downloader) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			d.userAgent = trimmed
		}
	}
}

// Download saves non-empty artworks into dir using standard filenames (poster, fanart, clearlogo, banner).
func (d *Downloader) Download(ctx context.Context, dir string, art metanfo.Artworks) (*Result, error) {
	return d.DownloadPrefixed(ctx, dir, "", art)
}

// DownloadPrefixed downloads all non-empty artworks concurrently into dir, optionally prefixing
// each filename with "<prefix>-". Partial results are returned even if some downloads fail.
func (d *Downloader) DownloadPrefixed(ctx context.Context, dir, prefix string, art metanfo.Artworks) (*Result, error) {
	type job struct {
		kind       string
		rawURL     string
		defaultExt string
		target     *string
	}

	res := &Result{}
	jobs := []job{
		{kind: "poster", rawURL: art.Poster, defaultExt: ".jpg", target: &res.Poster},
		{kind: "fanart", rawURL: art.Fanart, defaultExt: ".jpg", target: &res.Fanart},
		{kind: "clearlogo", rawURL: art.ClearLogo, defaultExt: ".png", target: &res.ClearLogo},
		{kind: "banner", rawURL: art.Banner, defaultExt: ".jpg", target: &res.Banner},
	}

	hasWork := false
	for _, j := range jobs {
		if strings.TrimSpace(j.rawURL) != "" {
			hasWork = true
			break
		}
	}
	if !hasWork {
		return res, nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("artwork: create dir: %w", err)
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)

	for _, j := range jobs {
		if strings.TrimSpace(j.rawURL) == "" {
			continue
		}

		wg.Add(1)
		go func(j job) {
			defer wg.Done()

			baseName := j.kind
			if prefix != "" {
				baseName = prefix + "-" + j.kind
			}

			savedPath, err := d.fetchFile(ctx, dir, baseName, j.rawURL, j.defaultExt)
			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				errs = append(errs, fmt.Errorf("artwork: %s: %w", j.kind, err))
				return
			}
			*j.target = savedPath
		}(j)
	}

	wg.Wait()

	if len(errs) > 0 {
		return res, errors.Join(errs...)
	}
	return res, nil
}

func (d *Downloader) fetchFile(ctx context.Context, dir, baseName, rawURL, defaultExt string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	if d.userAgent != "" {
		req.Header.Set("User-Agent", d.userAgent)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	ext := detectExtension(resp.Header.Get("Content-Type"), rawURL, defaultExt)
	dst := filepath.Join(dir, baseName+ext)

	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}

	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, d.maxBytes+1))
	closeErr := f.Close()

	if copyErr != nil {
		_ = os.Remove(dst)
		return "", copyErr
	}
	if n > d.maxBytes {
		_ = os.Remove(dst)
		return "", fmt.Errorf("file exceeds max size of %d bytes", d.maxBytes)
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return "", closeErr
	}

	return dst, nil
}

func detectExtension(contentType, rawURL, fallback string) string {
	if mediaType, _, err := mime.ParseMediaType(contentType); err == nil {
		switch mediaType {
		case "image/jpeg":
			return ".jpg"
		case "image/png":
			return ".png"
		case "image/webp":
			return ".webp"
		}
	}

	if u, err := url.Parse(rawURL); err == nil {
		ext := strings.ToLower(filepath.Ext(u.Path))
		switch ext {
		case ".jpg", ".jpeg":
			return ".jpg"
		case ".png", ".webp":
			return ext
		}
	}

	return fallback
}
