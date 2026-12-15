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
					"video_content": {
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
						],
						"artists": [
							{"role": {"type": "director"}, "person": {"name": "جمشید محمودی"}},
							{"role": {"type": "actor"}, "person": {"name": "هادی حجازی فر", "image": {"path": "https://img/a1.jpg"}}}
						]
					}
				}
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
	if len(m.Directors) != 1 || len(m.Actors) != 1 || m.Actors[0].Thumb != "https://img/a1.jpg" {
		t.Errorf("Directors=%#v Actors=%#v", m.Directors, m.Actors)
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
