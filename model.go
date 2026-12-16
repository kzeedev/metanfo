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
	Cast          []Person
	Artworks      Artworks
}

// Person represents a cast or crew member and their optional role and portrait URL.
type Person struct {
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
