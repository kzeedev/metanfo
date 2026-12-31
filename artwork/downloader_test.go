package artwork

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestDownloadPrefixedArtworksAndCast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/poster.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("poster-data"))
		case "/a1.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("png-data"))
		case "/a2.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("jpg-data"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	dl := New(WithHTTPClient(srv.Client()))

	media := &metanfo.Media{
		Artworks: metanfo.Artworks{
			Poster: srv.URL + "/poster.jpg",
		},
		Cast: []metanfo.Person{
			{Name: "Mone Kamishiraishi", Thumb: srv.URL + "/a1.png"},
			{Name: "No Photo Person", Thumb: ""},
			{Name: "Mone Kamishiraishi", Thumb: srv.URL + "/a2.jpg"},
			{Name: "Missing:Photo/Person", Thumb: srv.URL + "/missing.jpg"},
		},
	}

	res, err := dl.DownloadPrefixed(context.Background(), dir, "Your Name", media)
	if err == nil {
		t.Fatalf("expected error for missing cast photo, got nil")
	}

	wantPoster := filepath.Join(dir, "Your Name-poster.jpg")
	if res.Poster != wantPoster {
		t.Errorf("Poster = %q, want %q", res.Poster, wantPoster)
	}
	if len(res.Cast) != len(media.Cast) {
		t.Fatalf("len(Cast) = %d, want %d", len(res.Cast), len(media.Cast))
	}

	want0 := filepath.Join(dir, ".actors", "Mone_Kamishiraishi.png")
	want2 := filepath.Join(dir, ".actors", "Mone_Kamishiraishi_2.jpg")
	if res.Cast[0] != want0 {
		t.Errorf("Cast[0] = %q, want %q", res.Cast[0], want0)
	}
	if res.Cast[1] != "" {
		t.Errorf("Cast[1] = %q, want empty", res.Cast[1])
	}
	if res.Cast[2] != want2 {
		t.Errorf("Cast[2] = %q, want %q", res.Cast[2], want2)
	}
	if res.Cast[3] != "" {
		t.Errorf("Cast[3] = %q, want empty on 404", res.Cast[3])
	}

	for _, p := range []string{wantPoster, want0, want2} {
		if _, statErr := os.Stat(p); statErr != nil {
			t.Errorf("expected file %s to exist: %v", p, statErr)
		}
	}
}

func TestDownloadNoThumbsSkipsActorsDir(t *testing.T) {
	dir := t.TempDir()
	dl := New()

	res, err := dl.Download(context.Background(), dir, &metanfo.Media{
		Cast: []metanfo.Person{{Name: "Someone"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Cast) != 1 || res.Cast[0] != "" {
		t.Errorf("unexpected cast paths: %#v", res.Cast)
	}
	if _, statErr := os.Stat(filepath.Join(dir, ".actors")); !os.IsNotExist(statErr) {
		t.Errorf("expected .actors dir not to be created when no thumbs are available")
	}
}

func TestDownloadMaxBytesEnforced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("0123456789abcdef"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	dl := New(WithHTTPClient(srv.Client()), WithMaxBytes(8))

	res, err := dl.Download(context.Background(), dir, &metanfo.Media{
		Artworks: metanfo.Artworks{Poster: srv.URL + "/poster.jpg"},
	})
	if err == nil {
		t.Fatalf("expected error when file exceeds maxBytes")
	}
	if res.Poster != "" {
		t.Errorf("expected Poster path to be empty on size limit error, got %q", res.Poster)
	}
}

func TestDownloadRetryAndCastURLDedup(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("img-bytes"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	dl := New(WithHTTPClient(srv.Client()))

	sharedURL := srv.URL + "/shared.jpg"
	res, err := dl.Download(context.Background(), dir, &metanfo.Media{
		Cast: []metanfo.Person{
			{Name: "Same Person", Role: "Actor", Thumb: sharedURL},
			{Name: "Same Person", Role: "Director", Thumb: sharedURL},
		},
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2 (1 failed attempt + 1 retried deduplicated download)", hits.Load())
	}
	want := filepath.Join(dir, ".actors", "Same_Person.jpg")
	if res.Cast[0] != want || res.Cast[1] != want {
		t.Errorf("Cast = %#v, want both entries to reference %q", res.Cast, want)
	}
}
