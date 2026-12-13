package metanfo

// Media holds normalized metadata for a movie or TV show fetched from a Provider.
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

// Actor represents a cast member and their optional character role and portrait URL.
type Actor struct {
	Name  string
	Role  string
	Thumb string
}

// Artworks holds image URLs or local file paths for a Media item's visual assets.
type Artworks struct {
	Poster    string
	Fanart    string
	ClearLogo string
	Banner    string
}
