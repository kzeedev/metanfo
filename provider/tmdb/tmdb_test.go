package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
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
		{"tt1375666", "", metanfo.MediaTypeAny, true},
		{"imdb:tt1375666", "", metanfo.MediaTypeAny, true},
		{"https://www.imdb.com/title/tt1375666/", "", metanfo.MediaTypeAny, true},
		{"filimo:abc12", "", metanfo.MediaTypeAny, false},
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
	var details tmdbapi.MovieDetails
	raw := `{
		"id": 27205,
		"imdb_id": "tt1375666",
		"title": "Inception",
		"original_title": "Inception",
		"release_date": "2010-07-16",
		"overview": "Dreams inside dreams.",
		"vote_average": 8.4,
		"vote_count": 35000,
		"runtime": 148,
		"poster_path": "/poster.jpg",
		"backdrop_path": "/backdrop.jpg",
		"credits": {
			"cast": [{"name": "Leonardo DiCaprio", "character": "Cobb", "profile_path": "/leo.jpg"}],
			"crew": [{"name": "Christopher Nolan", "job": "Director", "profile_path": "/nolan.jpg"}]
		}
	}`
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("unmarshal movie details: %v", err)
	}

	m := p.mapMovie(&details)
	if m.Type != metanfo.MediaTypeMovie || m.IDs["tmdb"] != "27205" || m.IDs["imdb"] != "tt1375666" {
		t.Errorf("unexpected mapped movie IDs/type: %#v", m)
	}
	if m.Year != 2010 || m.Runtime != 148 || m.Votes != 35000 {
		t.Errorf("unexpected movie fields: Year=%d Runtime=%d Votes=%d", m.Year, m.Runtime, m.Votes)
	}
	if len(m.Directors) != 1 || m.Directors[0] != "Christopher Nolan" {
		t.Errorf("Directors = %#v", m.Directors)
	}
	if len(m.Cast) != 2 || m.Cast[0].Name != "Leonardo DiCaprio" || m.Cast[0].Role != "Cobb" || m.Cast[1].Name != "Christopher Nolan" || m.Cast[1].Role != "Director" {
		t.Errorf("Cast = %#v", m.Cast)
	}
	if m.Artworks.Poster == "" || m.Artworks.Fanart == "" {
		t.Errorf("expected poster and fanart URLs, got %#v", m.Artworks)
	}
}

func TestExtractIMDbIDAndResolveFindByID(t *testing.T) {
	if got := extractIMDbID("https://www.imdb.com/title/TT1375666/"); got != "tt1375666" {
		t.Errorf("extractIMDbID = %q, want tt1375666", got)
	}
	if got := extractIMDbID("tmdb:27205"); got != "" {
		t.Errorf("extractIMDbID(tmdb) = %q, want empty", got)
	}

	findRes := &tmdbapi.FindByID{
		MovieResults: []struct {
			Adult            bool    `json:"adult"`
			BackdropPath     string  `json:"backdrop_path"`
			GenreIDs         []int64 `json:"genre_ids"`
			ID               int64   `json:"id"`
			OriginalLanguage string  `json:"original_language"`
			OriginalTitle    string  `json:"original_title"`
			Overview         string  `json:"overview"`
			PosterPath       string  `json:"poster_path"`
			ReleaseDate      string  `json:"release_date"`
			Title            string  `json:"title"`
			Video            bool    `json:"video"`
			Popularity       float32 `json:"popularity"`
			tmdbapi.VoteMetrics
		}{{ID: 27205}},
		TvResults: []struct {
			OriginalName     string   `json:"original_name"`
			ID               int64    `json:"id"`
			Name             string   `json:"name"`
			FirstAirDate     string   `json:"first_air_date"`
			PosterPath       string   `json:"poster_path"`
			GenreIDs         []int64  `json:"genre_ids"`
			OriginalLanguage string   `json:"original_language"`
			BackdropPath     string   `json:"backdrop_path"`
			Overview         string   `json:"overview"`
			OriginCountry    []string `json:"origin_country"`
			Popularity       float32  `json:"popularity"`
			tmdbapi.VoteMetrics
		}{{ID: 1399}},
	}

	id, mType, err := resolveFindByID(findRes, metanfo.MediaTypeAny)
	if err != nil || id != 27205 || mType != metanfo.MediaTypeMovie {
		t.Errorf("resolveFindByID(any) = (%d, %q, %v), want (27205, movie, nil)", id, mType, err)
	}
	id, mType, err = resolveFindByID(findRes, metanfo.MediaTypeTVShow)
	if err != nil || id != 1399 || mType != metanfo.MediaTypeTVShow {
		t.Errorf("resolveFindByID(tvshow) = (%d, %q, %v), want (1399, tvshow, nil)", id, mType, err)
	}
	if _, _, err := resolveFindByID(&tmdbapi.FindByID{}, metanfo.MediaTypeAny); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("resolveFindByID(empty) = %v, want ErrNotFound", err)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	key := strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
	if key == "" {
		t.Skip("TMDB_API_KEY not set")
	}

	p, err := New(key)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	inputs := []string{
		"tt0133093",
		"tt0468569",
		"tt0903747",
		"https://www.themoviedb.org/movie/1003596-avengers-doomsday",
		"https://www.themoviedb.org/movie/969681-spider-man-brand-new-day",
	}
	for _, in := range inputs {
		t.Run(in, func(t *testing.T) {
			m, err := p.Fetch(context.Background(), in, metanfo.MediaTypeAny)
			if err != nil {
				t.Fatalf("Fetch(%q) failed: %v", in, err)
			}
			if m.Title == "" || m.IDs["tmdb"] == "" {
				t.Errorf("incomplete media for %q: Title=%q IDs=%v", in, m.Title, m.IDs)
			}
		})
	}
}
