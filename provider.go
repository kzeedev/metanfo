package metanfo

import (
	"context"
)

type MediaType string

const (
	MediaTypeMovie  MediaType = "movie"
	MediaTypeTVShow MediaType = "tvshow"
	MediaTypeAny    MediaType = ""
)

type Provider interface {
	Name() string
	CanHandleID(id string) bool
	Fetch(ctx context.Context, id string, mediaType MediaType) (*Media, error)
	Search(ctx context.Context, query string, mediaType MediaType) ([]SearchResult, error)
}

type SearchResult struct {
	ID        string
	Title     string
	Year      int
	MediaType MediaType
	PosterURL string
	Provider  string
}
