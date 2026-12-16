package tamashakhoneh

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestDefaultAndWithDomain(t *testing.T) {
	if p := New(); p.baseURL != "https://api.tmk.ir" {
		t.Errorf("default baseURL = %q, want https://api.tmk.ir", p.baseURL)
	}
	if p := New(WithDomain("https://www.tamashakhoneh.ir/")); p.baseURL != "https://api.tamashakhoneh.ir" {
		t.Errorf("WithDomain(tamashakhoneh.ir) = %q", p.baseURL)
	}
	if p := New(WithDomain("example.com")); p.baseURL != "https://api.tmk.ir" {
		t.Errorf("WithDomain(unknown) = %q, want default", p.baseURL)
	}
}

func TestCanHandleID(t *testing.T) {
	p := New()
	tests := []struct {
		id   string
		want bool
	}{
		{"tamashakhoneh:10032880", true},
		{"tmk:104331", true},
		{"https://tmk.ir/movies/10032880", true},
		{"https://www.tamashakhoneh.ir/series/104331", true},
		{"filimo:abc", false},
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
		case "/v4/utility/genres":
			_, _ = w.Write([]byte(`{"success":true,"data":[{"id":3,"name":"کمدی"}]}`))
		case "/v4/utility/countries":
			_, _ = w.Write([]byte(`{"success":true,"data":[{"country_code":"IR","country_fa":"ایران"}]}`))
		case "/v4/movies/10032880":
			_, _ = w.Write([]byte(`{
				"success": true,
				"data": {
					"id": 10032880,
					"title_fa": "طلاق به سبک ایرانی",
					"title_en": "Divorce Iranian Style",
					"description": "خلاصه فیلم",
					"poster_path": "https://asset.tamashakhoneh.ir/movies/1/poster",
					"cover_path": "https://asset.tamashakhoneh.ir/movies/1/cover",
					"publish_date": 1389,
					"imdb_code": "tt3184622",
					"imdb_rank": 7.5,
					"country": "IR",
					"movie_length": 74,
					"genres": [3],
					"like": 10,
					"dislike": 2,
					"casts": [
						{"role": 1, "fullname_fa": "فرید کلهر", "cast_role": {"fa": "کارگردان", "en": "Director"}},
						{"role": 0, "fullname_fa": "حامد کمیلی", "profile_picture": "https://api.tamashakhoneh.ir/assets/casts/134565", "cast_role": {"fa": "بازیگر", "en": "Actor"}},
						{"role": 0, "fullname_fa": "بدون عکس", "profile_picture": "https://api.tamashakhoneh.ir/assets/casts/000000"}
					]
				}
			}`))
		case "/v5/series/104331":
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":104331,"title_fa":"شریعتی بدون روتوش","publish_date":1401,"epizod_rank_float":6.4}}`))
		case "/v4/search":
			_, _ = w.Write([]byte(`{"success":true,"data":[{"id":10032880,"title_fa":"طلاق به سبک ایرانی","publish_date":1389,"is_series":0},{"id":104331,"title_fa":"شریعتی بدون روتوش","publish_date":1401,"is_series":1}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	m, err := p.Fetch(context.Background(), "https://tamashakhoneh.ir/movies/10032880", "")
	if err != nil {
		t.Fatalf("Fetch movie failed: %v", err)
	}
	if m.Type != metanfo.MediaTypeMovie || m.IDs["imdb"] != "tt3184622" || len(m.Genres) != 1 || len(m.Countries) != 1 {
		t.Errorf("unexpected movie: %#v", m)
	}
	if len(m.Directors) != 1 || len(m.Cast) != 3 || m.Cast[2].Thumb != "" || m.Cast[2].Role != "بازیگر" {
		t.Errorf("expected full cast with fallback role and placeholder thumb stripped: Directors=%#v Cast=%#v", m.Directors, m.Cast)
	}

	s, err := p.Fetch(context.Background(), "tmk:104331", "")
	if err != nil || s.Type != metanfo.MediaTypeTVShow || s.Rating != 6.4 {
		t.Fatalf("Fetch series = %#v, %v", s, err)
	}

	res, err := p.Search(context.Background(), "ایران", metanfo.MediaTypeAny)
	if err != nil || len(res) != 2 {
		t.Fatalf("Search all = %#v, %v", res, err)
	}
	for _, item := range res {
		fetched, err := p.Fetch(context.Background(), item.ID, item.MediaType)
		if err != nil {
			t.Fatalf("round-trip Fetch(%q, %q) failed: %v", item.ID, item.MediaType, err)
		}
		if fetched.Type != item.MediaType || fetched.Title != item.Title {
			t.Errorf("round-trip mismatch for %q: got (%q, %q), want (%q, %q)", item.ID, fetched.Type, fetched.Title, item.MediaType, item.Title)
		}
	}

	tvRes, err := p.Search(context.Background(), "ایران", metanfo.MediaTypeTVShow)
	if err != nil || len(tvRes) != 1 || tvRes[0].ID != "tamashakhoneh:104331" {
		t.Fatalf("Search tvshow = %#v, %v", tvRes, err)
	}

	if _, err := p.Fetch(context.Background(), "bad", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "https://tmk.ir/movies/99999999", ""); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	cases := []struct {
		url      string
		wantType metanfo.MediaType
	}{
		{"https://tmk.ir/series/100849", metanfo.MediaTypeTVShow},
		{"https://tmk.ir/movies/10032880", metanfo.MediaTypeMovie},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			m, err := p.Fetch(context.Background(), tc.url, metanfo.MediaTypeAny)
			if err != nil {
				t.Fatalf("Fetch(%q) failed: %v", tc.url, err)
			}
			if m.Title == "" || m.IDs["tamashakhoneh"] == "" || m.Type != tc.wantType {
				t.Errorf("unexpected media for %q: Title=%q Type=%q IDs=%v", tc.url, m.Title, m.Type, m.IDs)
			}
		})
	}
}
