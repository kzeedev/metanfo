package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kzeedev/metanfo"
	"github.com/kzeedev/metanfo/artwork"
)

func TestParseMediaType(t *testing.T) {
	tests := []struct {
		raw     string
		want    metanfo.MediaType
		wantErr bool
	}{
		{"", metanfo.MediaTypeAny, false},
		{"movie", metanfo.MediaTypeMovie, false},
		{"MOVIE", metanfo.MediaTypeMovie, false},
		{"tv", metanfo.MediaTypeTVShow, false},
		{"tvshow", metanfo.MediaTypeTVShow, false},
		{"series", metanfo.MediaTypeTVShow, false},
		{"anime", "", true},
	}

	for _, tc := range tests {
		got, err := parseMediaType(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Errorf("parseMediaType(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("parseMediaType(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestApplyLocalMediaPaths(t *testing.T) {
	dir := filepath.Join("movies", "Inception")
	media := &metanfo.Media{
		Artworks: metanfo.Artworks{
			Poster: "https://example.com/poster.jpg",
			Fanart: "https://example.com/fanart.jpg",
		},
		Actors: []metanfo.Actor{
			{Name: "Actor One", Thumb: "https://example.com/a1.jpg"},
			{Name: "Actor Two", Thumb: "https://example.com/a2.jpg"},
		},
	}

	res := &artwork.Result{
		Poster: filepath.Join(dir, "poster.jpg"),
		Fanart: "",
		Actors: []string{
			filepath.Join(dir, ".actors", "Actor_One.jpg"),
			"",
		},
	}

	applyLocalMediaPaths(dir, media, res)

	if media.Artworks.Poster != "poster.jpg" {
		t.Errorf("Poster = %q, want poster.jpg", media.Artworks.Poster)
	}
	if media.Artworks.Fanart != "" {
		t.Errorf("Fanart = %q, want empty on failed download", media.Artworks.Fanart)
	}
	if media.Actors[0].Thumb != ".actors/Actor_One.jpg" {
		t.Errorf("Actors[0].Thumb = %q, want .actors/Actor_One.jpg", media.Actors[0].Thumb)
	}
	if media.Actors[1].Thumb != "" {
		t.Errorf("Actors[1].Thumb = %q, want empty", media.Actors[1].Thumb)
	}
}

func TestBuildHTTPClient(t *testing.T) {
	hc, err := buildHTTPClient("http://127.0.0.1:8080", 5*time.Second)
	if err != nil {
		t.Fatalf("buildHTTPClient valid proxy failed: %v", err)
	}
	if hc.Timeout != 5*time.Second {
		t.Errorf("Timeout = %v, want 5s", hc.Timeout)
	}

	if _, err := buildHTTPClient("://bad-url", 5*time.Second); err == nil {
		t.Errorf("expected error for invalid proxy URL")
	}
}
