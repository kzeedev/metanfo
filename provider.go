package metanfo

import (
	"context"
)

// MediaType classifies a media item as a movie, TV show, or unspecified.
type MediaType string

const (
	// MediaTypeMovie represents a standalone feature film.
	MediaTypeMovie MediaType = "movie"
	// MediaTypeTVShow represents a TV series, miniseries, or episodic program.
	MediaTypeTVShow MediaType = "tvshow"
	// MediaTypeAny indicates no media type filter or hint.
	MediaTypeAny MediaType = ""
)

// Provider is implemented by each upstream metadata source (e.g., TMDB, IMDb, Filimo).
type Provider interface {
	// Name returns the unique lowercase identifier for the provider.
	Name() string
	// CanHandleID reports whether the provider recognizes the given ID or URL.
	CanHandleID(id string) bool
	// Fetch retrieves normalized metadata for the given ID or URL.
	Fetch(ctx context.Context, id string, mediaType MediaType) (*Media, error)
	// Search queries the provider for media matching query, optionally filtered by mediaType.
	Search(ctx context.Context, query string, mediaType MediaType) ([]SearchResult, error)
}

// SearchResult represents a single candidate item returned by Provider.Search.
type SearchResult struct {
	ID        string
	Title     string
	Year      int
	MediaType MediaType
	PosterURL string
	Provider  string
}
