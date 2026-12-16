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
		{"tt0133093", true},
		{"tt0468569", true},
		{"tt0903747", true},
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

	p := New()
	if _, err := p.Fetch(context.Background(), "tt1375666", ""); !errors.Is(err, ErrFetchDisabled) {
		t.Errorf("Fetch(tt1375666) = %v, want ErrFetchDisabled", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Search(ctx, "Inception", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("Search(cancelled) = %v, want context.Canceled", err)
	}
}
