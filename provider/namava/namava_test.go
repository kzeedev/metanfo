package namava

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestCanHandleID(t *testing.T) {
	p := New()
	tests := []struct {
		id   string
		want bool
	}{
		{"namava:12345", true},
		{"https://www.namava.ir/movie/12345-title", true},
		{"https://namava.ir/series/67890", true},
		{"filimo:abc12", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := p.CanHandleID(tc.id); got != tc.want {
			t.Errorf("CanHandleID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestFetchAndSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2.0/medias/12345/single-movie":
			_, _ = w.Write([]byte(`{
				"succeeded": true,
				"result": {
					"id": 12345,
					"caption": "فیلم نماوا",
					"originalName": "Namava Movie",
					"about": "<p><strong>خلاصه</strong>&nbsp;داستان</p><p>بخش دوم</p>",
					"year": 2023,
					"mediaDuration": 110,
					"imdb": "7.9",
					"imdbId": "tt7654321",
					"imageUrl": "/Content/Upload/Images/poster.jpg",
					"coverLandscape": "/Content/Upload/Images/fanart.jpg",
					"logoImageUrl": "/Content/Upload/Images/logo.png",
					"categories": [{"categoryName": "درام"}],
					"countryProducers": [{"name": "ایران"}],
					"casts": [
						{"castName": "کارگردان تست", "castRole": "Director"},
						{"castName": "بازیگر تست", "castRole": "Actor", "castImageUrl": "/Content/Upload/Images/a1.jpg"}
					]
				}
			}`))
		case "/v3.0/search/advance":
			_, _ = w.Write([]byte(`{
				"succeeded": true,
				"result": {
					"result_items": [{
						"groups": {
							"Media": {
								"items": [
									{"id": "12345", "name": "فیلم نماوا", "type": "Movie", "startProductionYear": "1402", "image_url": "/p.jpg"},
									{"id": 67890, "name": "سریال نماوا", "type": "Series", "year": 2024, "image_url": "/s.jpg"}
								]
							}
						}
					}]
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(
		WithBaseURL(srv.URL),
		WithImageBaseURL("https://static.namava.ir"),
		WithHTTPClient(srv.Client()),
	)

	m, err := p.Fetch(context.Background(), "https://www.namava.ir/movie/12345", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if m.Type != metanfo.MediaTypeMovie || m.IDs["namava"] != "12345" || m.IDs["imdb"] != "tt7654321" {
		t.Errorf("unexpected media identity: %#v", m)
	}
	if m.Plot != "خلاصه داستان بخش دوم" {
		t.Errorf("Plot = %q, want %q", m.Plot, "خلاصه داستان بخش دوم")
	}
	if m.Rating != 7.9 || m.Runtime != 110 || m.Artworks.Poster != "https://static.namava.ir/Content/Upload/Images/poster.jpg" {
		t.Errorf("unexpected fields: Rating=%v Runtime=%d Poster=%q", m.Rating, m.Runtime, m.Artworks.Poster)
	}
	if len(m.Directors) != 1 || len(m.Cast) != 2 || m.Cast[1].Thumb != "https://static.namava.ir/Content/Upload/Images/a1.jpg" {
		t.Errorf("Directors=%#v Cast=%#v", m.Directors, m.Cast)
	}

	allRes, err := p.Search(context.Background(), "نماوا", metanfo.MediaTypeAny)
	if err != nil || len(allRes) != 2 || allRes[0].ID != "namava:12345" || allRes[0].Year != 1402 || allRes[1].ID != "namava:67890" || allRes[1].Year != 2024 {
		t.Fatalf("Search all = %#v, %v", allRes, err)
	}

	res, err := p.Search(context.Background(), "نماوا", metanfo.MediaTypeTVShow)
	if err != nil || len(res) != 1 || res[0].ID != "namava:67890" {
		t.Fatalf("Search tvshow = %#v, %v", res, err)
	}

	if _, err := p.Fetch(context.Background(), "bad", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "namava:99999", metanfo.MediaTypeMovie); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	const u = "https://www.namava.ir/series/277479"
	m, err := p.Fetch(context.Background(), u, metanfo.MediaTypeAny)
	if err != nil {
		t.Fatalf("Fetch(%q) failed: %v", u, err)
	}
	if m.Title == "" || m.IDs["namava"] == "" || m.Type != metanfo.MediaTypeTVShow {
		t.Errorf("incomplete media for %q: Title=%q Type=%q IDs=%v", u, m.Title, m.Type, m.IDs)
	}
	if strings.Contains(m.Plot, "<p>") || strings.Contains(m.Plot, "<strong>") {
		t.Errorf("Plot still contains HTML tags: %q", m.Plot)
	}
}
