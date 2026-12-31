package nfo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestMarshalMovie(t *testing.T) {
	m := &metanfo.Media{
		IDs: map[string]string{
			"imdb": "tt1375666",
			"tmdb": "27205",
		},
		Type:          metanfo.MediaTypeMovie,
		Title:         "Inception",
		OriginalTitle: "Inception",
		Year:          2010,
		Plot:          "A thief steals corporate secrets.",
		Rating:        8.8,
		Votes:         2500000,
		Runtime:       148,
		Genres:        []string{"Action", "Sci-Fi"},
		Countries:     []string{"United States"},
		Directors:     []string{"Christopher Nolan"},
		Cast: []metanfo.Person{
			{Name: "Leonardo DiCaprio", Role: "Cobb", Thumb: ".actors/Leonardo_DiCaprio.jpg"},
			{Name: "", Role: "Ignored"},
		},
		Artworks: metanfo.Artworks{
			Poster:    "poster.jpg",
			Fanart:    "fanart.jpg",
			ClearLogo: "clearlogo.png",
			Banner:    "banner.jpg",
		},
	}

	data, err := Marshal(m)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	xmlStr := string(data)

	checks := []string{
		`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`,
		`<movie>`,
		`<title>Inception</title>`,
		`<year>2010</year>`,
		`<runtime>148</runtime>`,
		`<rating name="default" max="10" default="true">`,
		`<value>8.8</value>`,
		`<votes>2500000</votes>`,
		`<uniqueid type="tmdb" default="true">27205</uniqueid>`,
		`<uniqueid type="imdb">tt1375666</uniqueid>`,
		`<director>Christopher Nolan</director>`,
		`<name>Leonardo DiCaprio</name>`,
		`<thumb>.actors/Leonardo_DiCaprio.jpg</thumb>`,
		`<thumb aspect="poster">poster.jpg</thumb>`,
		`<thumb aspect="clearlogo">clearlogo.png</thumb>`,
		`<thumb aspect="banner">banner.jpg</thumb>`,
		`<fanart>`,
		`<thumb>fanart.jpg</thumb>`,
	}
	for _, want := range checks {
		if !strings.Contains(xmlStr, want) {
			t.Errorf("expected XML to contain %q\ngot:\n%s", want, xmlStr)
		}
	}
	if strings.Contains(xmlStr, "Ignored") {
		t.Errorf("expected cast member with empty name to be omitted")
	}
}

func TestMarshalTVShowAndWriteFile(t *testing.T) {
	m := &metanfo.Media{
		IDs:   map[string]string{"sheyda": "368768fd60d"},
		Type:  metanfo.MediaTypeTVShow,
		Title: "Aban",
		Year:  1403,
	}

	path := filepath.Join(t.TempDir(), "nested", "tvshow.nfo")
	if err := WriteFile(path, m); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	xmlStr := string(raw)
	if !strings.Contains(xmlStr, "<tvshow>") {
		t.Errorf("expected <tvshow> root element, got:\n%s", xmlStr)
	}
	if !strings.Contains(xmlStr, `<uniqueid type="sheyda" default="true">368768fd60d</uniqueid>`) {
		t.Errorf("expected sheyda default uniqueid, got:\n%s", xmlStr)
	}
}

func TestMarshalUnsupportedMediaType(t *testing.T) {
	if _, err := Marshal(&metanfo.Media{Type: metanfo.MediaTypeAny}); !errors.Is(err, metanfo.ErrUnsupportedMediaType) {
		t.Errorf("Marshal(empty type) = %v, want ErrUnsupportedMediaType", err)
	}
}

func TestBuildUniqueIDsSkipsEmptyDefault(t *testing.T) {
	m := &metanfo.Media{
		IDs:   map[string]string{"tmdb": "", "filimo": "abc12"},
		Type:  metanfo.MediaTypeMovie,
		Title: "Test",
	}
	raw, err := Marshal(m)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	xmlStr := string(raw)
	if !strings.Contains(xmlStr, `<uniqueid type="filimo" default="true">abc12</uniqueid>`) {
		t.Errorf("expected filimo uniqueid to be default, got:\n%s", xmlStr)
	}
}
