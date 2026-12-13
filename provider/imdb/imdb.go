// Package imdb implements a metanfo.Provider backed by IMDb title pages and search.
package imdb

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	imdbapi "github.com/StalkR/imdb"
	"github.com/kzeedev/metanfo"
)

var idPattern = regexp.MustCompile(`tt\d{7,9}`)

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

// Fetch retrieves metadata for an IMDb title ID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cleanID := extractID(id)
	if cleanID == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	t, err := imdbapi.NewTitle(p.clientWithContext(ctx), cleanID)
	if err != nil {
		if errors.Is(err, imdbapi.ErrInvalidID) {
			return nil, metanfo.ErrUnsupportedID
		}
		return nil, err
	}

	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = mapMediaType(t.Type)
	}

	rating, _ := strconv.ParseFloat(t.Rating, 64)

	return &metanfo.Media{
		IDs: map[string]string{
			"imdb": t.ID,
		},
		Type:      resolvedType,
		Title:     t.Name,
		Year:      t.Year,
		Plot:      t.Description,
		Rating:    rating,
		Votes:     t.RatingCount,
		Runtime:   parseDurationMinutes(t.Duration),
		Genres:    t.Genres,
		Countries: t.Nationalities,
		Directors: extractNames(t.Directors),
		Actors:    extractActors(t.Actors),
		Artworks: metanfo.Artworks{
			Poster: t.Poster.ContentURL,
		},
	}, nil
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

func extractNames(names []imdbapi.Name) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n.FullName != "" {
			out = append(out, n.FullName)
		}
	}
	return out
}

func extractActors(names []imdbapi.Name) []metanfo.Actor {
	out := make([]metanfo.Actor, 0, len(names))
	for _, n := range names {
		if n.FullName != "" {
			out = append(out, metanfo.Actor{
				Name: n.FullName,
			})
		}
	}
	return out
}

func parseDurationMinutes(raw string) int {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0
	}
	if d, err := time.ParseDuration(raw); err == nil {
		return int(d.Minutes())
	}
	return 0
}
