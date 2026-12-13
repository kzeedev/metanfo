package metanfo_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/kzeedev/metanfo"
)

type stubProvider struct {
	name      string
	canHandle func(id string) bool
	fetch     func(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error)
	search    func(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error)
}

func (s *stubProvider) Name() string { return s.name }
func (s *stubProvider) CanHandleID(id string) bool {
	if s.canHandle != nil {
		return s.canHandle(id)
	}
	return false
}
func (s *stubProvider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	if s.fetch != nil {
		return s.fetch(ctx, id, mediaType)
	}
	return nil, metanfo.ErrNotFound
}
func (s *stubProvider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	if s.search != nil {
		return s.search(ctx, query, mediaType)
	}
	return nil, nil
}

func TestClientNoProviders(t *testing.T) {
	c := metanfo.New()
	if len(c.Providers()) != 0 {
		t.Fatalf("expected 0 providers, got %v", c.Providers())
	}
	if _, err := c.Fetch(context.Background(), "id", ""); !errors.Is(err, metanfo.ErrNoProviders) {
		t.Errorf("Fetch error = %v, want ErrNoProviders", err)
	}
	if _, err := c.FetchFrom(context.Background(), "p", "id", ""); !errors.Is(err, metanfo.ErrProviderNotFound) {
		t.Errorf("FetchFrom error = %v, want ErrProviderNotFound", err)
	}
	if _, err := c.Search(context.Background(), "q", ""); !errors.Is(err, metanfo.ErrNoProviders) {
		t.Errorf("Search error = %v, want ErrNoProviders", err)
	}
	if _, err := c.SearchFrom(context.Background(), "p", "q", ""); !errors.Is(err, metanfo.ErrNoProviders) {
		t.Errorf("SearchFrom error = %v, want ErrNoProviders", err)
	}
}

func TestClientFetchRouting(t *testing.T) {
	p1 := &stubProvider{
		name:      "alpha",
		canHandle: func(id string) bool { return id == "a:1" },
		fetch: func(_ context.Context, id string, _ metanfo.MediaType) (*metanfo.Media, error) {
			return &metanfo.Media{Title: "Alpha " + id}, nil
		},
	}
	p2 := &stubProvider{
		name:      "beta",
		canHandle: func(id string) bool { return id == "b:2" },
		fetch: func(_ context.Context, id string, _ metanfo.MediaType) (*metanfo.Media, error) {
			return &metanfo.Media{Title: "Beta " + id}, nil
		},
	}

	c := metanfo.New(metanfo.WithProvider(p1, nil, p2))
	if got := c.Providers(); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Fatalf("Providers() = %v", got)
	}

	m, err := c.Fetch(context.Background(), "  b:2  ", metanfo.MediaTypeMovie)
	if err != nil || m.Title != "Beta b:2" {
		t.Fatalf("Fetch(b:2) = %#v, %v", m, err)
	}

	if _, err := c.Fetch(context.Background(), "unknown", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("Fetch(unknown) = %v, want ErrUnsupportedID", err)
	}

	m2, err := c.FetchFrom(context.Background(), "ALPHA", "a:1", "")
	if err != nil || m2.Title != "Alpha a:1" {
		t.Fatalf("FetchFrom(ALPHA) = %#v, %v", m2, err)
	}

	if _, err := c.FetchFrom(context.Background(), "missing", "a:1", ""); !errors.Is(err, metanfo.ErrProviderNotFound) {
		t.Errorf("FetchFrom(missing) = %v, want ErrProviderNotFound", err)
	}
}

func TestClientSearchAggregation(t *testing.T) {
	errBoom := errors.New("boom")
	pOK := &stubProvider{
		name: "ok",
		search: func(_ context.Context, query string, _ metanfo.MediaType) ([]metanfo.SearchResult, error) {
			return []metanfo.SearchResult{{ID: "ok:1", Title: query, Provider: "ok"}}, nil
		},
	}
	pFail := &stubProvider{
		name: "fail",
		search: func(_ context.Context, _ string, _ metanfo.MediaType) ([]metanfo.SearchResult, error) {
			return nil, errBoom
		},
	}

	// Partial failure still returns collected results.
	c := metanfo.New(metanfo.WithProvider(pOK, pFail))
	res, err := c.Search(context.Background(), "Inception", "")
	if err != nil {
		t.Fatalf("Search returned unexpected error: %v", err)
	}
	if len(res) != 1 || res[0].ID != "ok:1" {
		t.Fatalf("unexpected results: %#v", res)
	}

	// Blank query returns nil without calling providers.
	blank, err := c.Search(context.Background(), "   ", "")
	if err != nil || len(blank) != 0 {
		t.Fatalf("blank Search = %#v, %v", blank, err)
	}

	// SearchFrom targets a single provider.
	fromRes, err := c.SearchFrom(context.Background(), "ok", "Matrix", "")
	if err != nil || len(fromRes) != 1 || fromRes[0].Title != "Matrix" {
		t.Fatalf("SearchFrom = %#v, %v", fromRes, err)
	}

	// All providers failing returns joined error.
	cFail := metanfo.New(metanfo.WithProvider(pFail))
	if _, err := cFail.Search(context.Background(), "Inception", ""); !errors.Is(err, errBoom) {
		t.Errorf("all-fail Search error = %v, want %v", err, errBoom)
	}
}
