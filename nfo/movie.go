package nfo

import (
	"encoding/xml"

	"github.com/kzeedev/metanfo"
)

// Movie is the XML document structure for a Kodi/Jellyfin movie.nfo file.
type Movie struct {
	XMLName       xml.Name   `xml:"movie"`
	Title         string     `xml:"title"`
	OriginalTitle string     `xml:"originaltitle,omitempty"`
	Plot          string     `xml:"plot,omitempty"`
	Year          int        `xml:"year,omitempty"`
	Runtime       int        `xml:"runtime,omitempty"`
	Ratings       *Ratings   `xml:"ratings,omitempty"`
	UniqueIDs     []UniqueID `xml:"uniqueid,omitempty"`
	Genres        []string   `xml:"genre,omitempty"`
	Countries     []string   `xml:"country,omitempty"`
	Directors     []string   `xml:"director,omitempty"`
	Actors        []Actor    `xml:"actor,omitempty"`
	Thumbs        []Thumb    `xml:"thumb,omitempty"`
	Fanart        *Fanart    `xml:"fanart,omitempty"`
}

// FromMovie converts a metanfo.Media movie into an NFO Movie document.
func FromMovie(m *metanfo.Media) *Movie {
	return &Movie{
		Title:         m.Title,
		OriginalTitle: m.OriginalTitle,
		Plot:          m.Plot,
		Year:          m.Year,
		Runtime:       m.Runtime,
		Ratings:       buildRatings(m.Rating, m.Votes),
		UniqueIDs:     buildUniqueIDs(m.IDs),
		Genres:        m.Genres,
		Countries:     m.Countries,
		Directors:     m.Directors,
		Actors:        buildActors(m.Actors),
		Thumbs:        buildThumbs(m.Artworks),
		Fanart:        buildFanart(m.Artworks.Fanart),
	}
}
