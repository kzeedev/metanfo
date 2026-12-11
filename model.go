package metanfo

type Media struct {
	IDs           map[string]string
	Type          MediaType
	Title         string
	OriginalTitle string
	Year          int
	Plot          string
	Rating        float64
	Votes         int
	Runtime       int
	Genres        []string
	Countries     []string
	Directors     []string
	Actors        []Actor
	Artworks      Artworks
}

type Actor struct {
	Name  string
	Role  string
	Thumb string
}

type Artworks struct {
	Poster    string
	Fanart    string
	ClearLogo string
	Banner    string
}
