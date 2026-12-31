package filmnet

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
		{"filmnet:ab12_c", true},
		{"https://filmnet.ir/contents/ab12_c/slug", true},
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
		case "/video-contents/ab12":
			_, _ = w.Write([]byte(`{
				"data": {
					"id": "uuid-ab12",
					"short_id": "ab12",
					"title": "پوست شیر",
					"original_name": "The Lion Skin",
					"summary": "خلاصه سریال",
					"year": 1401,
					"duration": "01:05:00",
					"rate": 8.5,
					"imdb_id": "tt2222222",
					"type": "series",
					"poster_image": {"path": "https://img/p.jpg"},
					"cover_image": {"path": "https://img/c.jpg"},
					"logo_image": {"path": "https://img/l.png"},
					"categories": [
						{"type": "genre", "items": [{"title": "درام"}]},
						{"type": "territory", "items": [{"title": "ایران"}]}
					]
				}
			}`))
		case "/video-contents/uuid-ab12/artists":
			_, _ = w.Write([]byte(`{
				"data": [
					{"person_role": {"title": "کارگردان"}, "person": {"name": "جمشید محمودی", "avatar_image": {"path": "https://img/dir.jpg"}}},
					{"person_role": {"title": "بازیگر"}, "person": {"name": "هادی حجازی فر", "avatar_image": {"path": "https://img/a1.jpg"}}}
				]
			}`))
		case "/video-contents":
			if r.URL.Query().Get("query") == "array" {
				_, _ = w.Write([]byte(`{
					"data": [
						{"short_id": "ab12", "title": "پوست شیر", "year": 1401, "type": "series", "poster_image": {"path": "https://img/p.jpg"}},
						{"short_id": "mv99", "title": "فیلم تستی", "year": 1402, "type": "single_video", "poster_image": {"path": "https://img/m.jpg"}}
					]
				}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"data": {
					"video_contents": [
						{"short_id": "ab12", "title": "پوست شیر", "year": 1401, "type": "series", "poster_image": {"path": "https://img/p.jpg"}},
						{"short_id": "mv99", "title": "فیلم تستی", "year": 1402, "type": "single_video", "poster_image": {"path": "https://img/m.jpg"}}
					]
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))

	m, err := p.Fetch(context.Background(), "https://filmnet.ir/contents/ab12", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if m.Type != metanfo.MediaTypeTVShow || m.IDs["filmnet"] != "ab12" || m.IDs["imdb"] != "tt2222222" {
		t.Errorf("unexpected media identity: %#v", m)
	}
	if m.Runtime != 65 || m.Rating != 8.5 || len(m.Genres) != 1 || len(m.Countries) != 1 {
		t.Errorf("unexpected fields: Runtime=%d Rating=%v Genres=%v Countries=%v", m.Runtime, m.Rating, m.Genres, m.Countries)
	}
	if len(m.Directors) != 1 || m.Directors[0] != "جمشید محمودی" || len(m.Cast) != 2 || m.Cast[0].Role != "کارگردان" || m.Cast[1].Role != "بازیگر" || m.Cast[1].Thumb != "https://img/a1.jpg" {
		t.Errorf("Directors=%#v Cast=%#v", m.Directors, m.Cast)
	}

	res, err := p.Search(context.Background(), "پوست", metanfo.MediaTypeTVShow)
	if err != nil || len(res) != 1 || res[0].ID != "filmnet:ab12" {
		t.Fatalf("Search nested tvshow = %#v, %v", res, err)
	}

	arrRes, err := p.Search(context.Background(), "array", metanfo.MediaTypeAny)
	if err != nil || len(arrRes) != 2 || arrRes[0].ID != "filmnet:ab12" || arrRes[1].ID != "filmnet:mv99" {
		t.Fatalf("Search array = %#v, %v", arrRes, err)
	}

	if _, err := p.Fetch(context.Background(), "bad", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "filmnet:missing", ""); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestCleanHTMLAndPercentageRating(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data": {
				"short_id": "scoQbJZ",
				"title": "پوست شیر",
				"summary": "<p><strong>سریال پوست شیر</strong>، ماجرای&nbsp;نعیم</p>",
				"rate": 93.0,
				"type": "series"
			}
		}`))
	}))
	defer srv.Close()

	p := New(WithBaseURL(srv.URL), WithHTTPClient(srv.Client()))
	m, err := p.Fetch(context.Background(), "filmnet:scoQbJZ", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if m.Plot != "سریال پوست شیر، ماجرای نعیم" {
		t.Errorf("Plot = %q, want stripped plain text", m.Plot)
	}
	if m.Rating != 9.3 {
		t.Errorf("Rating = %v, want 9.3", m.Rating)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	const u = "https://filmnet.ir/contents/scnA7yr"
	m, err := p.Fetch(context.Background(), u, metanfo.MediaTypeAny)
	if err != nil {
		t.Fatalf("Fetch(%q) failed: %v", u, err)
	}
	if m.Title == "" || m.IDs["filmnet"] == "" || len(m.Cast) == 0 {
		t.Errorf("incomplete media for %q: Title=%q IDs=%v Cast=%d", u, m.Title, m.IDs, len(m.Cast))
	}
}
