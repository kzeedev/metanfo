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

const defaultMaxBytes int64 = 25 << 20 // 25 MB

type Option func(*Downloader)

type Downloader struct {
	httpClient *http.Client
	maxBytes   int64
}

type Result struct {
	Poster    string
	Fanart    string
	ClearLogo string
	Banner    string
}

func New(opts ...Option) *Downloader {
	d := &Downloader{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		maxBytes: defaultMaxBytes,
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

func WithHTTPClient(hc *http.Client) Option {
	return func(d *Downloader) {
		if hc != nil {
			d.httpClient = hc
		}
	}
}

func WithMaxBytes(n int64) Option {
	return func(d *Downloader) {
		if n > 0 {
			d.maxBytes = n
		}
	}
}

func (d *Downloader) Download(ctx context.Context, dir string, art metanfo.Artworks) (*Result, error) {
	return d.DownloadPrefixed(ctx, dir, "", art)
}

func (d *Downloader) DownloadPrefixed(ctx context.Context, dir, prefix string, art metanfo.Artworks) (*Result, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("artwork: create dir: %w", err)
	}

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

	_, copyErr := io.Copy(f, io.LimitReader(resp.Body, d.maxBytes))
	closeErr := f.Close()

	if copyErr != nil {
		_ = os.Remove(dst)
		return "", copyErr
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
