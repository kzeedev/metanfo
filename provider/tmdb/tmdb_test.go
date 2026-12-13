package tmdb

import (
	"context"
	"errors"
	"testing"

	tmdbapi "github.com/cyruzin/golang-tmdb"
	"github.com/kzeedev/metanfo"
)

func TestCanHandleAndExtractID(t *testing.T) {
	p := &Provider{}

	tests := []struct {
		raw      string
		wantID   string
		wantType metanfo.MediaType
		handle   bool
	}{
		{"tmdb:27205", "27205", metanfo.MediaTypeAny, true},
		{"tmdb:movie:27205", "27205", metanfo.MediaTypeMovie, true},
		{"TMDB:tv:1399", "1399", metanfo.MediaTypeTVShow, true},
		{"tmdb:series:1399", "1399", metanfo.MediaTypeTVShow, true},
		{"https://www.themoviedb.org/movie/27205-inception", "27205", metanfo.MediaTypeMovie, true},
		{"https://themoviedb.org/tv/1399-game-of-thrones", "1399", metanfo.MediaTypeTVShow, true},
		{"imdb:tt1375666", "", metanfo.MediaTypeAny, false},
		{"", "", metanfo.MediaTypeAny, false},
	}

	for _, tc := range tests {
		if got := p.CanHandleID(tc.raw); got != tc.handle {
			t.Errorf("CanHandleID(%q) = %v, want %v", tc.raw, got, tc.handle)
		}
		gotID, gotType := extractID(tc.raw)
		if gotID != tc.wantID || gotType != tc.wantType {
			t.Errorf("extractID(%q) = (%q, %q), want (%q, %q)", tc.raw, gotID, gotType, tc.wantID, tc.wantType)
		}
	}
}

func TestHelpers(t *testing.T) {
	if got := parseYear("2010-07-16"); got != 2010 {
		t.Errorf("parseYear = %d, want 2010", got)
	}
	if got := parseYear("bad"); got != 0 {
		t.Errorf("parseYear(bad) = %d, want 0", got)
	}
	if got := imageLangParam("fa-IR", "en-US"); got != "fa,en,null" {
		t.Errorf("imageLangParam = %q, want fa,en,null", got)
	}
	if got := imageLangParam("en-US", "en-GB"); got != "en,null" {
		t.Errorf("imageLangParam dedup = %q, want en,null", got)
	}
	if !isNotFoundError(tmdbapi.Error{StatusCode: tmdbStatusNotFound}) {
		t.Errorf("expected isNotFoundError true for status 34")
	}
	if isNotFoundError(errors.New("other")) {
		t.Errorf("expected isNotFoundError false for generic error")
	}
}

func TestNeedsFallbackAndFetchValidation(t *testing.T) {
	p := &Provider{apiKey: "test", language: "fa-IR", fallbackLanguage: "en-US"}
	if !p.needsFallback(&metanfo.Media{Title: "Inception", Plot: ""}) {
		t.Errorf("expected needsFallback true when plot is empty")
	}
	if p.needsFallback(&metanfo.Media{Title: "Inception", Plot: "Plot"}) {
		t.Errorf("expected needsFallback false when both title and plot are set")
	}

	if _, err := p.Fetch(context.Background(), "not-a-number", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("Fetch(invalid) = %v, want ErrUnsupportedID", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Fetch(ctx, "tmdb:27205", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("Fetch(cancelled) = %v, want context.Canceled", err)
	}
}

func TestMapMovie(t *testing.T) {
	p := &Provider{}
	details := &tmdbapi.MovieDetails{
		ID:            27205,
		IMDbID:        "tt1375666",
		Title:         "Inception",
		OriginalTitle: "Inception",
		ReleaseDate:   "2010-07-16",
		Overview:      "Dreams inside dreams.",
		VoteAverage:   8.4,
		VoteCount:     35000,
		Runtime:       148,
		PosterPath:    "/poster.jpg",
		BackdropPath:  "/backdrop.jpg",
	}

	m := p.mapMovie(details)
	if m.Type != metanfo.MediaTypeMovie || m.IDs["tmdb"] != "27205" || m.IDs["imdb"] != "tt1375666" {
		t.Errorf("unexpected mapped movie IDs/type: %#v", m)
	}
	if m.Year != 2010 || m.Runtime != 148 || m.Votes != 35000 {
		t.Errorf("unexpected movie fields: Year=%d Runtime=%d Votes=%d", m.Year, m.Runtime, m.Votes)
	}
	if m.Artworks.Poster == "" || m.Artworks.Fanart == "" {
		t.Errorf("expected poster and fanart URLs, got %#v", m.Artworks)
	}
}
