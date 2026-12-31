package telewebion

import (
	"context"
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
		{"telewebion:0x12ab34", true},
		{"TELEWEBION:0x12ab34", true},
		{"0x12ab34", true},
		{"https://telewebion.com/episode/0x12ab34", true},
		{"https://telewebion.ir/product/slug/0x12ab34", true},
		{"filimo:abc12", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := p.CanHandleID(tc.id); got != tc.want {
			t.Errorf("CanHandleID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestFetchAndSearchDisabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/content/get-content" && r.URL.Query().Get("content_id") == "0x12ab34" {
			_, _ = w.Write([]byte(`{
				"body": {
					"content": [{
						"content_id": "0x12ab34",
						"content_type": "SERIAL",
						"persian_title": "مختارنامه",
						"english_title": "Mokhtarnameh",
						"story": "خلاصه سریال",
						"duration": 55,
						"gregorian_release": 2010,
						"imdb_rank": "8.2",
						"imdb_tt": "tt1774591",
						"genres": [{"title": "تاریخی"}],
						"countries": [{"title": "ایران"}],
						"director": [{"person": {"title": "داوود میرباقری"}}],
						"actors": [{"person": {"title": "فریبرز عرب نیا", "image": "/casts/a1.jpg"}}],
						"media": {
							"vertical_poster": "poster-id",
							"horizontal_big_poster": "https://cdn/fanart.jpg",
							"logo_type": "/logos/logo.png"
						}
					}]
				}
			}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	p := New(
		WithBaseURL(srv.URL),
		WithImageBaseURL("https://img.cdn/banners"),
		WithLegacyCDNURL("https://legacy.cdn"),
		WithHTTPClient(srv.Client()),
	)

	m, err := p.Fetch(context.Background(), "telewebion:0x12ab34", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if m.Type != metanfo.MediaTypeTVShow || m.IDs["telewebion"] != "0x12ab34" || m.IDs["imdb"] != "tt1774591" {
		t.Errorf("unexpected media identity: %#v", m)
	}
	if m.Rating != 8.2 || m.Year != 2010 || m.Runtime != 55 {
		t.Errorf("Rating=%v Year=%d Runtime=%d", m.Rating, m.Year, m.Runtime)
	}
	if m.Artworks.Poster != "https://img.cdn/banners/poster-id/default" ||
		m.Artworks.Fanart != "https://cdn/fanart.jpg" ||
		m.Artworks.ClearLogo != "https://legacy.cdn/logos/logo.png" {
		t.Errorf("Artworks = %#v", m.Artworks)
	}
	if len(m.Directors) != 1 || len(m.Cast) != 2 || m.Cast[0].Role != "بازیگر" || m.Cast[0].Thumb != "https://legacy.cdn/casts/a1.jpg" || m.Cast[1].Role != "کارگردان" {
		t.Errorf("Directors=%#v Cast=%#v", m.Directors, m.Cast)
	}

	if _, err := p.Search(context.Background(), "q", ""); !errors.Is(err, ErrSearchDisabled) {
		t.Errorf("Search error = %v, want ErrSearchDisabled", err)
	}
	if _, err := p.Fetch(context.Background(), "bad", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "0xdeadbeef", ""); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	const u = "https://telewebion.ir/product/0xc847d4c"
	m, err := p.Fetch(context.Background(), u, metanfo.MediaTypeAny)
	if err != nil {
		t.Fatalf("Fetch(%q) failed: %v", u, err)
	}
	if m.Title == "" || m.IDs["telewebion"] == "" {
		t.Errorf("incomplete media for %q: Title=%q IDs=%v", u, m.Title, m.IDs)
	}
}
