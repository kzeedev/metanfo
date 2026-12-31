package filimo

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
		{"filimo:abc12", true},
		{"FILIMO:AbC12", true},
		{"https://www.filimo.com/n/abc12", true},
		{"https://www.filimo.com/m/abc12", true},
		{"https://filimo.com/m/xyz99/slug", true},
		{"https://filimo.com/n/xyz99/slug", true},
		{"namava:12345", false},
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
		case "/movie/movie/one/uid/abc12":
			_, _ = w.Write([]byte(`{
				"data": {
					"General": {
						"uid": "abc12",
						"title": "تلقین",
						"title_en": "Inception",
						"descr": "خلاصه فیلم",
						"pro_year": "2010",
						"duration": {"value": 8880, "text": "148 دقیقه"},
						"rate_avrage": "8.8",
						"imdb_id": "tt1375666",
						"cover": "https://img/cover.jpg",
						"movie_logo": "https://img/logo.png",
						"serial": {"enable": false},
						"thumbnails": {"movie_img_b": "https://img/poster.jpg"},
						"categories": [{"title": "علمی تخیلی"}],
						"countries": [{"title": "آمریکا"}],
						"director": [{"name": "کریستوفر نولان"}]
					},
					"Crew": [
						{
							"post_info": {"title": "بازیگر", "title_en": "Actor"},
							"profile": [{"name": "لئوناردو دی کاپریو", "pic": "https://img/leo.jpg"}]
						},
						{
							"post_info": {"title": "نویسنده", "title_en": "Writer"},
							"profile": [{"name": "کریستوفر نولان", "pic": "https://img/nolan.jpg"}]
						}
					]
				}
			}`))
		case "/movie/movie/list/tagid/1000300/text/Inception/sug/on":
			_, _ = w.Write([]byte(`{
				"data": [
					{"uid": "abc12", "movie_title": "تلقین", "pro_year": "2010", "serial": {"enable": false}, "pic": {"movie_img_b": "https://img/p1.jpg"}},
					{"uid": "ser99", "movie_title": "سریال تستی", "pro_year": "1403", "serial": {"enable": true}, "pic": {"movie_img_m": "https://img/p2.jpg"}}
				]
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	m, err := p.Fetch(context.Background(), "https://www.filimo.com/n/abc12", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if m.Type != metanfo.MediaTypeMovie || m.IDs["filimo"] != "abc12" || m.IDs["imdb"] != "tt1375666" {
		t.Errorf("unexpected media identity: %#v", m)
	}
	if m.Year != 2010 || m.Runtime != 148 || m.Rating != 8.8 {
		t.Errorf("Year=%d Runtime=%d Rating=%v", m.Year, m.Runtime, m.Rating)
	}
	if len(m.Directors) != 1 || len(m.Cast) != 2 || m.Cast[0].Thumb != "https://img/leo.jpg" || m.Cast[1].Name != "کریستوفر نولان" {
		t.Errorf("Directors=%#v Cast=%#v", m.Directors, m.Cast)
	}

	res, err := p.Search(context.Background(), "Inception", metanfo.MediaTypeMovie)
	if err != nil || len(res) != 1 || res[0].ID != "filimo:abc12" {
		t.Fatalf("Search movie = %#v, %v", res, err)
	}

	if _, err := p.Fetch(context.Background(), "bad", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "filimo:missing", ""); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestStringDurationAndDirectorDedup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"General": {
					"uid": "str90",
					"title": "فیلم",
					"duration": "90 دقیقه",
					"director": [{"name": "اصغر فرهادی"}]
				},
				"Crew": [
					{
						"post_info": {"title": "کارگردان", "title_en": "Director"},
						"profile": [{"name": "اصغر فرهادی"}]
					}
				]
			}
		}`))
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	m, err := p.Fetch(context.Background(), "filimo:str90", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if m.Runtime != 90 {
		t.Errorf("Runtime = %d, want 90", m.Runtime)
	}
	if len(m.Directors) != 1 || m.Directors[0] != "اصغر فرهادی" {
		t.Errorf("Directors = %#v, want single deduplicated director", m.Directors)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	urls := []string{
		"https://www.filimo.com/m/3995",
		"https://www.filimo.com/m/85436",
		"https://www.filimo.com/m/NmKDT",
	}
	for _, u := range urls {
		t.Run(u, func(t *testing.T) {
			m, err := p.Fetch(context.Background(), u, metanfo.MediaTypeAny)
			if err != nil {
				t.Fatalf("Fetch(%q) failed: %v", u, err)
			}
			if m.Title == "" || m.IDs["filimo"] == "" {
				t.Errorf("incomplete media for %q: Title=%q IDs=%v", u, m.Title, m.IDs)
			}
		})
	}
}
