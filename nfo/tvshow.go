package nfo

import (
	"encoding/xml"

	"github.com/kzeedev/metanfo"
)

// TVShow is the XML document structure for a Kodi/Jellyfin tvshow.nfo file.
type TVShow struct {
	XMLName       xml.Name   `xml:"tvshow"`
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

// FromTVShow converts a metanfo.Media TV show into an NFO TVShow document.
func FromTVShow(m *metanfo.Media) *TVShow {
	return &TVShow{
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
