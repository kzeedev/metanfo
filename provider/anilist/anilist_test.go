package anilist

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestCanHandleID(t *testing.T) {
	p := New()

	tests := []struct {
		id   string
		want bool
	}{
		{"anilist:16498", true},
		{"ANILIST:16498", true},
		{"al:21519", true},
		{"https://anilist.co/anime/16498", true},
		{"https://www.anilist.co/anime/16498/Shingeki-no-Kyojin/", true},
		{"https://anilist.co/manga/30002/Berserk", false},
		{"tmdb:12345", false},
		{"", false},
	}

	for _, tc := range tests {
		if got := p.CanHandleID(tc.id); got != tc.want {
			t.Errorf("CanHandleID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestFetchTVShowAndMovie(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req graphQLRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")

		idFloat, _ := req.Variables["id"].(float64)
		switch int(idFloat) {
		case 16498:
			_, _ = w.Write([]byte(`{
				"data": {
					"Media": {
						"id": 16498,
						"idMal": 16498,
						"format": "TV",
						"title": {"romaji": "Shingeki no Kyojin", "english": "Attack on Titan", "native": "進撃の巨人"},
						"description": "Humanity lives inside walls.<br><br><i>Source: AniList</i> &amp; more.",
						"seasonYear": 2013,
						"startDate": {"year": 2013},
						"averageScore": 85,
						"popularity": 1089024,
						"duration": 24,
						"genres": ["Action", "Drama"],
						"countryOfOrigin": "JP",
						"coverImage": {"extraLarge": "https://img/xl.jpg", "large": "https://img/l.jpg"},
						"bannerImage": "https://img/banner.jpg",
						"staff": {
							"edges": [
								{"role": "Director", "node": {"name": {"full": "Tetsurou Araki"}, "image": {"large": "https://img/staff1.jpg"}}},
								{"role": "Art Director", "node": {"name": {"full": "Shunichiro Yoshihara"}}}
							]
						},
						"characters": {
							"edges": [
								{
									"role": "MAIN",
									"node": {"name": {"full": "Eren Yeager"}},
									"voiceActors": [{"name": {"full": "Yuuki Kaji"}, "image": {"large": "https://img/va1.jpg"}}]
								}
							]
						}
					}
				}
			}`))
		case 21519:
			_, _ = w.Write([]byte(`{
				"data": {
					"Media": {
						"id": 21519,
						"idMal": 32281,
						"format": "MOVIE",
						"title": {"romaji": "Kimi no Na wa.", "english": "Your Name.", "native": "君の名は。"},
						"description": "Two teenagers share a profound connection.",
						"startDate": {"year": 2016},
						"meanScore": 86,
						"popularity": 600000,
						"duration": 107,
						"genres": ["Drama", "Romance"],
						"countryOfOrigin": "JP",
						"coverImage": {"large": "https://img/yn.jpg"}
					}
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[{"message":"Not Found.","status":404}],"data":{"Media":null}}`))
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	tv, err := p.Fetch(context.Background(), "https://anilist.co/anime/16498/Shingeki-no-Kyojin", "")
	if err != nil {
		t.Fatalf("Fetch TV failed: %v", err)
	}
	if tv.Type != metanfo.MediaTypeTVShow || tv.IDs["anilist"] != "16498" || tv.IDs["mal"] != "16498" {
		t.Errorf("unexpected TV identity: %#v", tv)
	}
	if tv.Title != "Attack on Titan" || tv.OriginalTitle != "進撃の巨人" || tv.Year != 2013 || tv.Rating != 8.5 {
		t.Errorf("unexpected TV fields: Title=%q Orig=%q Year=%d Rating=%v", tv.Title, tv.OriginalTitle, tv.Year, tv.Rating)
	}
	if tv.Plot != "Humanity lives inside walls.\nSource: AniList & more." {
		t.Errorf("Plot = %q", tv.Plot)
	}
	if len(tv.Directors) != 1 || tv.Directors[0] != "Tetsurou Araki" {
		t.Errorf("Directors = %#v", tv.Directors)
	}
	if len(tv.Cast) != 3 || tv.Cast[0].Name != "Yuuki Kaji" || tv.Cast[0].Role != "Eren Yeager" || tv.Cast[1].Thumb != "https://img/staff1.jpg" {
		t.Errorf("Cast = %#v", tv.Cast)
	}

	movie, err := p.Fetch(context.Background(), "al:21519", "")
	if err != nil {
		t.Fatalf("Fetch movie failed: %v", err)
	}
	if movie.Type != metanfo.MediaTypeMovie || movie.Year != 2016 || movie.Rating != 8.6 || movie.Runtime != 107 {
		t.Errorf("unexpected movie: %#v", movie)
	}

	if _, err := p.Fetch(context.Background(), "bad-id", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "anilist:9999999", ""); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"Page": {
					"media": [
						{"id": 16498, "format": "TV", "title": {"romaji": "Shingeki no Kyojin", "english": "Attack on Titan"}, "seasonYear": 2013, "coverImage": {"extraLarge": "https://img/1.jpg"}},
						{"id": 21519, "format": "MOVIE", "title": {"romaji": "Kimi no Na wa.", "english": "Your Name."}, "startDate": {"year": 2016}, "coverImage": {"large": "https://img/2.jpg"}}
					]
				}
			}
		}`))
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	all, err := p.Search(context.Background(), "Attack", metanfo.MediaTypeAny)
	if err != nil || len(all) != 2 {
		t.Fatalf("Search all = %#v, %v", all, err)
	}
	moviesOnly, err := p.Search(context.Background(), "Your Name", metanfo.MediaTypeMovie)
	if err != nil || len(moviesOnly) != 1 || moviesOnly[0].ID != "anilist:21519" {
		t.Fatalf("Search movie = %#v, %v", moviesOnly, err)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	urls := []string{
		"https://anilist.co/anime/154587",
		"https://anilist.co/anime/16498",
	}
	for _, u := range urls {
		t.Run(u, func(t *testing.T) {
			m, err := p.Fetch(context.Background(), u, metanfo.MediaTypeAny)
			if err != nil {
				t.Fatalf("Fetch(%q) failed: %v", u, err)
			}
			if m.Title == "" || m.IDs["anilist"] == "" || len(m.Cast) == 0 {
				t.Errorf("incomplete media for %q: Title=%q IDs=%v Cast=%d", u, m.Title, m.IDs, len(m.Cast))
			}
		})
	}
}
