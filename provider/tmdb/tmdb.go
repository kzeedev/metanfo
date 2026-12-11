package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	tmdbapi "github.com/cyruzin/golang-tmdb"
	"github.com/kzeedev/metanfo"
)

const (
	defaultLanguage         = "en-US"
	defaultFallbackLanguage = "en-US"
	maxActors               = 20
)

type Option func(*Provider)

type Provider struct {
	client           *tmdbapi.Client
	language         string
	fallbackLanguage string
}

func New(apiKey string, opts ...Option) (*Provider, error) {
	key := strings.TrimSpace(apiKey)

	var (
		c   *tmdbapi.Client
		err error
	)
	if strings.HasPrefix(key, "eyJ") {
		c, err = tmdbapi.InitV4(key)
	} else {
		c, err = tmdbapi.Init(key)
	}
	if err != nil {
		return nil, fmt.Errorf("tmdb: init client: %w", err)
	}

	c.SetClientAutoRetry()

	p := &Provider{
		client:           c,
		language:         defaultLanguage,
		fallbackLanguage: defaultFallbackLanguage,
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func WithLanguage(lang string) Option {
	return func(p *Provider) {
		if l := strings.TrimSpace(lang); l != "" {
			p.language = l
		}
	}
}

func WithFallbackLanguage(lang string) Option {
	return func(p *Provider) {
		p.fallbackLanguage = strings.TrimSpace(lang)
	}
}

func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.client.SetClientConfig(*hc)
		}
	}
}

func (p *Provider) Name() string {
	return "tmdb"
}

func (p *Provider) CanHandleID(id string) bool {
	clean := normalizeID(id)
	if clean == "" {
		return false
	}
	_, err := strconv.Atoi(clean)
	return err == nil
}

func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	numID, err := strconv.Atoi(normalizeID(id))
	if err != nil {
		return nil, metanfo.ErrUnsupportedID
	}

	opts := map[string]string{
		"language":               p.language,
		"append_to_response":     "credits,external_ids,images",
		"include_image_language": imageLangParam(p.language, p.fallbackLanguage),
	}

	switch mediaType {
	case metanfo.MediaTypeMovie, "":
		details, err := p.client.GetMovieDetails(numID, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: fetch movie %d: %w", numID, err)
		}
		media := p.mapMovie(details)
		p.applyMovieFallback(ctx, numID, media)
		return media, nil

	case metanfo.MediaTypeTVShow:
		details, err := p.client.GetTVDetails(numID, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: fetch tv %d: %w", numID, err)
		}
		media := p.mapTVShow(details)
		p.applyTVFallback(ctx, numID, media)
		return media, nil

	default:
		return nil, fmt.Errorf("tmdb: unsupported media type %q", mediaType)
	}
}

func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	opts := map[string]string{
		"language": p.language,
	}

	switch mediaType {
	case metanfo.MediaTypeMovie:
		res, err := p.client.GetSearchMovies(query, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: search movies: %w", err)
		}
		out := make([]metanfo.SearchResult, 0, len(res.Results))
		for _, item := range res.Results {
			out = append(out, metanfo.SearchResult{
				ID:        "tmdb:" + strconv.FormatInt(item.ID, 10),
				Title:     item.Title,
				Year:      parseYear(item.ReleaseDate),
				MediaType: metanfo.MediaTypeMovie,
				PosterURL: imageURL(item.PosterPath),
				Provider:  p.Name(),
			})
		}
		return out, nil

	case metanfo.MediaTypeTVShow:
		res, err := p.client.GetSearchTVShow(query, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: search tv: %w", err)
		}
		out := make([]metanfo.SearchResult, 0, len(res.Results))
		for _, item := range res.Results {
			out = append(out, metanfo.SearchResult{
				ID:        "tmdb:" + strconv.FormatInt(item.ID, 10),
				Title:     item.Name,
				Year:      parseYear(item.FirstAirDate),
				MediaType: metanfo.MediaTypeTVShow,
				PosterURL: imageURL(item.PosterPath),
				Provider:  p.Name(),
			})
		}
		return out, nil
	default:
		res, err := p.client.GetSearchMulti(query, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: search multi: %w", err)
		}
		out := make([]metanfo.SearchResult, 0, len(res.Results))
		for _, item := range res.Results {
			switch item.MediaType {
			case "movie":
				out = append(out, metanfo.SearchResult{
					ID:        "tmdb:" + strconv.FormatInt(item.ID, 10),
					Title:     item.Title,
					Year:      parseYear(item.ReleaseDate),
					MediaType: metanfo.MediaTypeMovie,
					PosterURL: imageURL(item.PosterPath),
					Provider:  p.Name(),
				})
			case "tv":
				out = append(out, metanfo.SearchResult{
					ID:        "tmdb:" + strconv.FormatInt(item.ID, 10),
					Title:     item.Name,
					Year:      parseYear(item.FirstAirDate),
					MediaType: metanfo.MediaTypeTVShow,
					PosterURL: imageURL(item.PosterPath),
					Provider:  p.Name(),
				})
			}
		}
		return out, nil
	}
}

func (p *Provider) needsFallback(m *metanfo.Media) bool {
	if p.fallbackLanguage == "" || strings.EqualFold(p.language, p.fallbackLanguage) {
		return false
	}
	return m.Plot == "" || m.Title == ""
}

func (p *Provider) applyMovieFallback(ctx context.Context, id int, m *metanfo.Media) {
	if !p.needsFallback(m) || ctx.Err() != nil {
		return
	}
	fb, err := p.client.GetMovieDetails(id, map[string]string{"language": p.fallbackLanguage})
	if err != nil {
		return
	}
	if m.Title == "" {
		m.Title = fb.Title
	}
	if m.Plot == "" {
		m.Plot = fb.Overview
	}
}

func (p *Provider) applyTVFallback(ctx context.Context, id int, m *metanfo.Media) {
	if !p.needsFallback(m) || ctx.Err() != nil {
		return
	}
	fb, err := p.client.GetTVDetails(id, map[string]string{"language": p.fallbackLanguage})
	if err != nil {
		return
	}
	if m.Title == "" {
		m.Title = fb.Name
	}
	if m.Plot == "" {
		m.Plot = fb.Overview
	}
}

func (p *Provider) mapMovie(r *tmdbapi.MovieDetails) *metanfo.Media {
	ids := map[string]string{
		"tmdb": strconv.FormatInt(r.ID, 10),
	}
	if r.IMDbID != "" {
		ids["imdb"] = r.IMDbID
	} else if r.MovieExternalIDs != nil && r.MovieExternalIDs.IMDbID != "" {
		ids["imdb"] = r.MovieExternalIDs.IMDbID
	}

	genres := make([]string, 0, len(r.Genres))
	for _, g := range r.Genres {
		if g.Name != "" {
			genres = append(genres, g.Name)
		}
	}

	countries := make([]string, 0, len(r.ProductionCountries))
	for _, c := range r.ProductionCountries {
		if c.Name != "" {
			countries = append(countries, c.Name)
		}
	}

	var (
		directors []string
		actors    []metanfo.Actor
		clearLogo string
	)

	if r.Credits.MovieCredits != nil {
		for _, c := range r.Credits.MovieCredits.Crew {
			if c.Job == "Director" && c.Name != "" {
				directors = append(directors, c.Name)
			}
		}
		limit := min(len(r.Credits.MovieCredits.Cast), maxActors)
		actors = make([]metanfo.Actor, 0, limit)
		for _, c := range r.Credits.MovieCredits.Cast[:limit] {
			actors = append(actors, metanfo.Actor{
				Name:  c.Name,
				Role:  c.Character,
				Thumb: imageURL(c.ProfilePath),
			})
		}
	}

	if r.Images != nil && len(r.Images.Logos) > 0 {
		clearLogo = imageURL(r.Images.Logos[0].FilePath)
	}

	return &metanfo.Media{
		IDs:           ids,
		Type:          metanfo.MediaTypeMovie,
		Title:         r.Title,
		OriginalTitle: r.OriginalTitle,
		Year:          parseYear(r.ReleaseDate),
		Plot:          r.Overview,
		Rating:        float64(r.VoteAverage),
		Votes:         int(r.VoteCount),
		Runtime:       r.Runtime,
		Genres:        genres,
		Countries:     countries,
		Directors:     directors,
		Actors:        actors,
		Artworks: metanfo.Artworks{
			Poster:    imageURL(r.PosterPath),
			Fanart:    imageURL(r.BackdropPath),
			ClearLogo: clearLogo,
		},
	}
}

func (p *Provider) mapTVShow(r *tmdbapi.TVDetails) *metanfo.Media {
	ids := map[string]string{
		"tmdb": strconv.FormatInt(r.ID, 10),
	}
	if r.TVExternalIDs != nil && r.TVExternalIDs.IMDbID != "" {
		ids["imdb"] = r.TVExternalIDs.IMDbID
	}

	genres := make([]string, 0, len(r.Genres))
	for _, g := range r.Genres {
		if g.Name != "" {
			genres = append(genres, g.Name)
		}
	}
	countries := make([]string, 0, len(r.ProductionCountries))
	for _, c := range r.ProductionCountries {
		if c.Name != "" {
			countries = append(countries, c.Name)
		}
	}

	var (
		runtime   int
		actors    []metanfo.Actor
		clearLogo string
	)
	if len(r.EpisodeRunTime) > 0 {
		runtime = r.EpisodeRunTime[0]
	}

	if r.Credits.TVCredits != nil {
		limit := min(len(r.Credits.TVCredits.Cast), maxActors)
		actors = make([]metanfo.Actor, 0, limit)
		for _, c := range r.Credits.TVCredits.Cast[:limit] {
			actors = append(actors, metanfo.Actor{
				Name:  c.Name,
				Role:  c.Character,
				Thumb: imageURL(c.ProfilePath),
			})
		}
	}

	if r.TVImagesAppend.Images != nil && len(r.TVImagesAppend.Images.Logos) > 0 {
		clearLogo = imageURL(r.TVImagesAppend.Images.Logos[0].FilePath)
	}

	return &metanfo.Media{
		IDs:           ids,
		Type:          metanfo.MediaTypeTVShow,
		Title:         r.Name,
		OriginalTitle: r.OriginalName,
		Year:          parseYear(r.FirstAirDate),
		Plot:          r.Overview,
		Rating:        float64(r.VoteAverage),
		Votes:         int(r.VoteCount),
		Runtime:       runtime,
		Genres:        genres,
		Countries:     countries,
		Actors:        actors,
		Artworks: metanfo.Artworks{
			Poster:    imageURL(r.PosterPath),
			Fanart:    imageURL(r.BackdropPath),
			ClearLogo: clearLogo,
		},
	}
}

func imageURL(path string) string {
	if path == "" {
		return ""
	}
	return tmdbapi.GetImageURL(path, tmdbapi.Original)
}

func normalizeID(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(strings.ToLower(id), "tmdb:") {
		return strings.TrimSpace(id[5:])
	}
	return id
}

func parseYear(date string) int {
	if len(date) < 4 {
		return 0
	}
	y, _ := strconv.Atoi(date[:4])
	return y
}

func imageLangParam(lang, fallback string) string {
	langs := make([]string, 0, 3)
	add := func(l string) {
		short := strings.SplitN(strings.TrimSpace(l), "-", 2)[0]
		if short == "" {
			return
		}
		for _, existing := range langs {
			if existing == short {
				return
			}
		}
		langs = append(langs, short)
	}

	add(lang)
	add(fallback)
	langs = append(langs, "null")
	return strings.Join(langs, ",")
}
