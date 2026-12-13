package artwork

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestDownloadPrefixedArtworksAndActors(t *testing.T) {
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
		Actors: []metanfo.Actor{
			{Name: "Mone Kamishiraishi", Thumb: srv.URL + "/a1.png"},
			{Name: "No Photo Actor", Thumb: ""},
			{Name: "Mone Kamishiraishi", Thumb: srv.URL + "/a2.jpg"},
			{Name: "Missing:Photo/Actor", Thumb: srv.URL + "/missing.jpg"},
		},
	}

	res, err := dl.DownloadPrefixed(context.Background(), dir, "Your Name", media)
	if err == nil {
		t.Fatalf("expected error for missing actor photo, got nil")
	}

	wantPoster := filepath.Join(dir, "Your Name-poster.jpg")
	if res.Poster != wantPoster {
		t.Errorf("Poster = %q, want %q", res.Poster, wantPoster)
	}
	if len(res.Actors) != len(media.Actors) {
		t.Fatalf("len(Actors) = %d, want %d", len(res.Actors), len(media.Actors))
	}

	want0 := filepath.Join(dir, ".actors", "Mone_Kamishiraishi.png")
	want2 := filepath.Join(dir, ".actors", "Mone_Kamishiraishi_2.jpg")
	if res.Actors[0] != want0 {
		t.Errorf("Actors[0] = %q, want %q", res.Actors[0], want0)
	}
	if res.Actors[1] != "" {
		t.Errorf("Actors[1] = %q, want empty", res.Actors[1])
	}
	if res.Actors[2] != want2 {
		t.Errorf("Actors[2] = %q, want %q", res.Actors[2], want2)
	}
	if res.Actors[3] != "" {
		t.Errorf("Actors[3] = %q, want empty on 404", res.Actors[3])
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
		Actors: []metanfo.Actor{{Name: "Someone"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res.Actors) != 1 || res.Actors[0] != "" {
		t.Errorf("unexpected actor paths: %#v", res.Actors)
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

