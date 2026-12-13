package imdb

import (
	"context"
	"errors"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestCanHandleID(t *testing.T) {
	p := New()

	tests := []struct {
		id   string
		want bool
	}{
		{"tt1375666", true},
		{"https://www.imdb.com/title/tt1375666/", true},
		{"https://imdb.com/title/tt0944947/?ref_=fn_al_tt_1", true},
		{"tmdb:27205", false},
		{"tt123", false},
		{"", false},
	}

	for _, tc := range tests {
		if got := p.CanHandleID(tc.id); got != tc.want {
			t.Errorf("CanHandleID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestHelpersAndValidation(t *testing.T) {
	if got := mapMediaType("TVSeries"); got != metanfo.MediaTypeTVShow {
		t.Errorf("mapMediaType(TVSeries) = %q, want tvshow", got)
	}
	if got := mapMediaType("Movie"); got != metanfo.MediaTypeMovie {
		t.Errorf("mapMediaType(Movie) = %q, want movie", got)
	}
	if got := parseDurationMinutes("2h28m"); got != 148 {
		t.Errorf("parseDurationMinutes(2h28m) = %d, want 148", got)
	}
	if got := parseDurationMinutes("invalid"); got != 0 {
		t.Errorf("parseDurationMinutes(invalid) = %d, want 0", got)
	}

	p := New()
	if _, err := p.Fetch(context.Background(), "bad-id", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("Fetch(bad-id) = %v, want ErrUnsupportedID", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Fetch(ctx, "tt1375666", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("Fetch(cancelled) = %v, want context.Canceled", err)
	}
	if _, err := p.Search(ctx, "Inception", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("Search(cancelled) = %v, want context.Canceled", err)
	}
}
