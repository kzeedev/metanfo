// Package imdb implements a metanfo.Provider backed by IMDb title pages and search.
package imdb

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	imdbapi "github.com/StalkR/imdb"
	"github.com/kzeedev/metanfo"
)

var (
	// ErrFetchDisabled is returned by Fetch because IMDb title page scraping is currently disabled.
	ErrFetchDisabled = errors.New("imdb: fetch is currently disabled")

	idPattern = regexp.MustCompile(`tt\d{7,9}`)
)

// Option configures an IMDb Provider created by New.
type Option func(*Provider)

// Provider fetches movie and TV show metadata from IMDb.
type Provider struct {
	httpClient *http.Client
}

// New creates an IMDb Provider with default HTTP settings and applies any provided Options.
func New(opts ...Option) *Provider {
	p := &Provider{
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// WithHTTPClient sets the HTTP client used for IMDb requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// Name returns the provider identifier ("imdb").
func (p *Provider) Name() string {
	return "imdb"
}

// CanHandleID reports whether id contains an IMDb title ID (e.g. "tt0133093" or an imdb.com URL).
func (p *Provider) CanHandleID(id string) bool {
	return extractID(id) != ""
}

// Fetch always returns ErrFetchDisabled because IMDb title page scraping is currently unavailable.
func (p *Provider) Fetch(_ context.Context, _ string, _ metanfo.MediaType) (*metanfo.Media, error) {
	return nil, ErrFetchDisabled
}

// Search queries IMDb for titles matching query, optionally filtered by mediaType.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	titles, err := imdbapi.SearchTitle(p.clientWithContext(ctx), query)
	if err != nil {
		return nil, err
	}

	results := make([]metanfo.SearchResult, 0, len(titles))
	for _, t := range titles {
		itemType := mapMediaType(t.Type)
		if mediaType != "" && itemType != "" && itemType != mediaType {
			continue
		}

		results = append(results, metanfo.SearchResult{
			ID:        t.ID,
			Title:     t.Name,
			Year:      t.Year,
			MediaType: itemType,
			PosterURL: t.Poster.ContentURL,
			Provider:  p.Name(),
		})
	}

	return results, nil
}

func (p *Provider) clientWithContext(ctx context.Context) *http.Client {
	hc := *p.httpClient
	hc.Transport = &contextRoundTripper{
		ctx:  ctx,
		base: hc.Transport,
	}
	return &hc
}

type contextRoundTripper struct {
	ctx  context.Context
	base http.RoundTripper
}

func (rt *contextRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req.Clone(rt.ctx))
}

func extractID(raw string) string {
	return idPattern.FindString(strings.TrimSpace(raw))
}

func mapMediaType(raw string) metanfo.MediaType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tvseries", "tvminiseries", "tv_series", "tv_miniseries":
		return metanfo.MediaTypeTVShow
	case "movie", "tvmovie", "video":
		return metanfo.MediaTypeMovie
	default:
		return metanfo.MediaTypeMovie
	}
}
