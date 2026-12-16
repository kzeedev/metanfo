// Package nfo encodes metanfo.Media values into Kodi/Jellyfin-compatible XML NFO files.
package nfo

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/kzeedev/metanfo"
)

const xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// UniqueID represents a provider-scoped identifier element in an NFO file.
type UniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

// Ratings wraps one or more Rating elements in an NFO file.
type Ratings struct {
	Items []Rating `xml:"rating"`
}

// Rating represents a single score and vote count on a 0–10 scale.
type Rating struct {
	Name    string  `xml:"name,attr"`
	Max     int     `xml:"max,attr"`
	Default bool    `xml:"default,attr,omitempty"`
	Value   float64 `xml:"value"`
	Votes   int     `xml:"votes,omitempty"`
}

// Person represents a cast/crew `<actor>` element in an NFO file.
type Person struct {
	Name  string `xml:"name"`
	Role  string `xml:"role,omitempty"`
	Thumb string `xml:"thumb,omitempty"`
}

// Thumb represents an artwork reference (poster, clearlogo, banner, or fanart).
type Thumb struct {
	Aspect string `xml:"aspect,attr,omitempty"`
	Value  string `xml:",chardata"`
}

// Fanart wraps backdrop artwork Thumbs in an NFO file.
type Fanart struct {
	Thumbs []Thumb `xml:"thumb"`
}

// Marshal serializes m into an indented XML NFO document.
func Marshal(m *metanfo.Media) ([]byte, error) {
	var buf bytes.Buffer
	if err := Encode(&buf, m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Encode writes m as an indented XML NFO document to w.
func Encode(w io.Writer, m *metanfo.Media) error {
	var doc any
	switch m.Type {
	case metanfo.MediaTypeMovie:
		doc = FromMovie(m)
	case metanfo.MediaTypeTVShow:
		doc = FromTVShow(m)
	default:
		return metanfo.ErrUnsupportedMediaType
	}

	if _, err := io.WriteString(w, xmlHeader); err != nil {
		return err
	}

	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}

	return enc.Flush()
}

// WriteFile marshals m to NFO XML and writes it to path, creating parent directories as needed.
func WriteFile(path string, m *metanfo.Media) error {
	data, err := Marshal(m)
	if err != nil {
		return err
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}

	return os.WriteFile(path, data, 0644)
}

func buildUniqueIDs(ids map[string]string) []UniqueID {
	if len(ids) == 0 {
		return nil
	}

	keys := make([]string, 0, len(ids))
	for k := range ids {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	defaultKey := keys[0]
	if _, ok := ids["tmdb"]; ok {
		defaultKey = "tmdb"
	} else if _, ok := ids["imdb"]; ok {
		defaultKey = "imdb"
	}

	res := make([]UniqueID, 0, len(ids))
	for _, k := range keys {
		val := ids[k]
		if val == "" {
			continue
		}

		res = append(res, UniqueID{
			Type:    k,
			Default: k == defaultKey,
			Value:   val,
		})
	}
	return res
}

func buildRatings(value float64, votes int) *Ratings {
	if value <= 0 {
		return nil
	}
	return &Ratings{
		Items: []Rating{
			{
				Name:    "default",
				Max:     10,
				Default: true,
				Value:   value,
				Votes:   votes,
			},
		},
	}
}

func buildCast(cast []metanfo.Person) []Person {
	if len(cast) == 0 {
		return nil
	}

	res := make([]Person, 0, len(cast))
	for _, p := range cast {
		if p.Name == "" {
			continue
		}
		res = append(res, Person{
			Name:  p.Name,
			Role:  p.Role,
			Thumb: p.Thumb,
		})
	}
	return res
}

func buildThumbs(art metanfo.Artworks) []Thumb {
	var thumbs []Thumb
	if art.Poster != "" {
		thumbs = append(thumbs, Thumb{Aspect: "poster", Value: art.Poster})
	}
	if art.ClearLogo != "" {
		thumbs = append(thumbs, Thumb{Aspect: "clearlogo", Value: art.ClearLogo})
	}
	if art.Banner != "" {
		thumbs = append(thumbs, Thumb{Aspect: "banner", Value: art.Banner})
	}

	return thumbs
}

func buildFanart(fanartURL string) *Fanart {
	if fanartURL == "" {
		return nil
	}
	return &Fanart{
		Thumbs: []Thumb{{Value: fanartURL}},
	}
}
