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
	defaultMaxBytes        int64 = 25 << 20 // 25 MB
	defaultUserAgent             = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	actorsDirName                = ".actors"
	maxConcurrentDownloads       = 5
	maxDownloadAttempts          = 3
	retryBaseDelay               = 200 * time.Millisecond
)

// Option configures a Downloader created by New.
type Option func(*Downloader)

// Downloader fetches media artwork and crew photo files concurrently with size limits and extension detection.
type Downloader struct {
	httpClient *http.Client
	maxBytes   int64
	userAgent  string
}

// Result holds the local file paths of artworks and cast/crew photos saved by Download or DownloadPrefixed.
type Result struct {
	Poster    string
	Fanart    string
	ClearLogo string
	Banner    string
	Cast      []string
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

// Download saves all available media artworks into dir and cast/crew photos into "<dir>/.actors".
func (d *Downloader) Download(ctx context.Context, dir string, media *metanfo.Media) (*Result, error) {
	return d.DownloadPrefixed(ctx, dir, "", media)
}

// DownloadPrefixed downloads all available media artworks into dir (optionally prefixed with "<prefix>-")
// and available cast/crew portrait photos into "<dir>/.actors". Partial results are returned even if some
// downloads fail.
func (d *Downloader) DownloadPrefixed(ctx context.Context, dir, prefix string, media *metanfo.Media) (*Result, error) {
	if media == nil {
		return &Result{}, nil
	}

	type job struct {
		label      string
		dir        string
		baseName   string
		rawURL     string
		defaultExt string
		targets    []*string
	}

	res := &Result{
		Cast: make([]string, len(media.Cast)),
	}

	var (
		jobs          []job
		needDir       bool
		needActorsDir bool
	)

	addArtworkJob := func(kind, rawURL, defaultExt string, target *string) {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			return
		}
		baseName := kind
		if prefix != "" {
			baseName = prefix + "-" + kind
		}
		needDir = true
		jobs = append(jobs, job{
			label:      kind,
			dir:        dir,
			baseName:   baseName,
			rawURL:     rawURL,
			defaultExt: defaultExt,
			targets:    []*string{target},
		})
	}

	addArtworkJob("poster", media.Artworks.Poster, ".jpg", &res.Poster)
	addArtworkJob("fanart", media.Artworks.Fanart, ".jpg", &res.Fanart)
	addArtworkJob("clearlogo", media.Artworks.ClearLogo, ".png", &res.ClearLogo)
	addArtworkJob("banner", media.Artworks.Banner, ".jpg", &res.Banner)

	actorsDir := filepath.Join(dir, actorsDirName)
	usedNames := make(map[string]int, len(media.Cast))
	castJobByURL := make(map[string]int, len(media.Cast))
	for i, person := range media.Cast {
		thumbURL := strings.TrimSpace(person.Thumb)
		if thumbURL == "" {
			continue
		}
		if idx, exists := castJobByURL[thumbURL]; exists {
			jobs[idx].targets = append(jobs[idx].targets, &res.Cast[i])
			continue
		}
		base := sanitizeFilename(person.Name)
		if base == "" {
			base = fmt.Sprintf("person_%d", i+1)
		}
		key := strings.ToLower(base)
		usedNames[key]++
		if usedNames[key] > 1 {
			base = fmt.Sprintf("%s_%d", base, usedNames[key])
		}
		needActorsDir = true
		castJobByURL[thumbURL] = len(jobs)
		jobs = append(jobs, job{
			label:      fmt.Sprintf("cast %q", person.Name),
			dir:        actorsDir,
			baseName:   base,
			rawURL:     thumbURL,
			defaultExt: ".jpg",
			targets:    []*string{&res.Cast[i]},
		})
	}

	if len(jobs) == 0 {
		return res, nil
	}

	if needDir {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return res, fmt.Errorf("artwork: create dir: %w", err)
		}
	}
	if needActorsDir {
		if err := os.MkdirAll(actorsDir, 0o755); err != nil {
			return res, fmt.Errorf("artwork: create actors dir: %w", err)
		}
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
		sem  = make(chan struct{}, maxConcurrentDownloads)
	)

	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()

			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				errs = append(errs, fmt.Errorf("artwork: %s: %w", j.label, ctx.Err()))
				mu.Unlock()
				return
			}

			savedPath, err := d.fetchFile(ctx, j.dir, j.baseName, j.rawURL, j.defaultExt)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, fmt.Errorf("artwork: %s: %w", j.label, err))
				return
			}
			for _, t := range j.targets {
				*t = savedPath
			}
		}(j)
	}

	wg.Wait()

	if len(errs) > 0 {
		return res, errors.Join(errs...)
	}
	return res, nil
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(name))
	lastUnderscore := false
	for _, r := range name {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if !lastUnderscore {
				b.WriteByte('_')
				lastUnderscore = true
			}
		case r < 32 || strings.ContainsRune(`<>:"/\|?*`, r):
			continue
		default:
			b.WriteRune(r)
			lastUnderscore = false
		}
	}
	return strings.Trim(b.String(), "._")
}

func (d *Downloader) fetchFile(ctx context.Context, dir, baseName, rawURL, defaultExt string) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= maxDownloadAttempts; attempt++ {
		savedPath, retryable, err := d.fetchFileOnce(ctx, dir, baseName, rawURL, defaultExt)
		if err == nil {
			return savedPath, nil
		}
		lastErr = err
		if !retryable || attempt == maxDownloadAttempts || ctx.Err() != nil {
			break
		}
		timer := time.NewTimer(retryBaseDelay * time.Duration(attempt))
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", ctx.Err()
		case <-timer.C:
		}
	}
	return "", lastErr
}

func (d *Downloader) fetchFileOnce(ctx context.Context, dir, baseName, rawURL, defaultExt string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", false, err
	}
	if d.userAgent != "" {
		req.Header.Set("User-Agent", d.userAgent)
	}

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return "", ctx.Err() == nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError
		return "", retryable, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	ext := detectExtension(resp.Header.Get("Content-Type"), rawURL, defaultExt)
	dst := filepath.Join(dir, baseName+ext)

	f, err := os.Create(dst)
	if err != nil {
		return "", false, err
	}

	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, d.maxBytes+1))
	closeErr := f.Close()

	if copyErr != nil {
		_ = os.Remove(dst)
		return "", ctx.Err() == nil, copyErr
	}
	if n > d.maxBytes {
		_ = os.Remove(dst)
		return "", false, fmt.Errorf("file exceeds max size of %d bytes", d.maxBytes)
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return "", false, closeErr
	}

	return dst, false, nil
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
