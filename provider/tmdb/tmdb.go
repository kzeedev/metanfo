// Package tmdb implements a metanfo.Provider backed by The Movie Database (TMDB) API.
package tmdb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	tmdbapi "github.com/cyruzin/golang-tmdb"
	"github.com/kzeedev/metanfo"
)

const (
	defaultLanguage         = "en-US"
	defaultFallbackLanguage = "en-US"
	tmdbStatusNotFound      = 34
)

var (
	prefixPattern = regexp.MustCompile(`(?i)^tmdb:(?:(movie|tv|tvshow|series):)?(\d+)$`)
	urlPattern    = regexp.MustCompile(`(?i)themoviedb\.org/(movie|tv)/(\d+)`)
	imdbPattern   = regexp.MustCompile(`(?i)\b(tt\d{7,9})\b`)
)

// Option configures a TMDB Provider created by New.
type Option func(*Provider)

// Provider fetches movie and TV show metadata from TMDB with optional language fallback.
type Provider struct {
	apiKey           string
	httpClient       *http.Client
	language         string
	fallbackLanguage string
}

// New creates a TMDB Provider authenticated with a v3 API key or v4 Bearer token.
func New(apiKey string, opts ...Option) (*Provider, error) {
	key := strings.TrimSpace(apiKey)

	if _, err := initTMDBClient(key, nil); err != nil {
		return nil, fmt.Errorf("tmdb: init client: %w", err)
	}

	p := &Provider{
		apiKey:           key,
		language:         defaultLanguage,
		fallbackLanguage: defaultFallbackLanguage,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

// WithLanguage sets the primary BCP-47 language code requested from TMDB (e.g. "fa-IR").
func WithLanguage(lang string) Option {
	return func(p *Provider) {
		if l := strings.TrimSpace(lang); l != "" {
			p.language = l
		}
	}
}

// WithFallbackLanguage sets the fallback language used when primary title or plot fields are empty.
func WithFallbackLanguage(lang string) Option {
	return func(p *Provider) {
		p.fallbackLanguage = strings.TrimSpace(lang)
	}
}

// WithHTTPClient sets the HTTP client used for TMDB API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// Name returns the provider identifier ("tmdb").
func (p *Provider) Name() string {
	return "tmdb"
}

// CanHandleID reports whether id is a TMDB prefixed ID ("tmdb:..."), themoviedb.org URL,
// or IMDb title ID/URL (resolved via TMDB's /find endpoint).
func (p *Provider) CanHandleID(id string) bool {
	if extractIMDbID(id) != "" {
		return true
	}
	clean, _ := extractID(id)
	return clean != ""
}

// Fetch retrieves movie or TV show metadata from TMDB by TMDB ID/URL or IMDb ID/URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	opts := map[string]string{
		"language":               p.language,
		"append_to_response":     "credits,external_ids,images",
		"include_image_language": imageLangParam(p.language, p.fallbackLanguage),
	}

	if imdbID := extractIMDbID(id); imdbID != "" {
		c, err := p.clientWithContext(ctx)
		if err != nil {
			return nil, err
		}
		return p.fetchByIMDbID(ctx, c, imdbID, mediaType, opts)
	}

	rawID, hintType := extractID(id)
	if rawID == "" {
		rawID = strings.TrimSpace(id)
	}
	numID, err := strconv.Atoi(rawID)
	if err != nil {
		return nil, metanfo.ErrUnsupportedID
	}

	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = hintType
	}

	c, err := p.clientWithContext(ctx)
	if err != nil {
		return nil, err
	}

	switch resolvedType {
	case metanfo.MediaTypeMovie:
		return p.fetchMovie(ctx, c, numID, opts)

	case metanfo.MediaTypeTVShow:
		return p.fetchTV(ctx, c, numID, opts)

	case "":
		media, err := p.fetchMovie(ctx, c, numID, opts)
		if err == nil {
			return media, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, metanfo.ErrNotFound) {
			return nil, err
		}
		tvMedia, tvErr := p.fetchTV(ctx, c, numID, opts)
		if tvErr == nil {
			return tvMedia, nil
		}
		if errors.Is(tvErr, metanfo.ErrNotFound) {
			return nil, metanfo.ErrNotFound
		}
		return nil, tvErr

	default:
		return nil, fmt.Errorf("tmdb: unsupported media type %q", mediaType)
	}
}

func (p *Provider) fetchByIMDbID(ctx context.Context, c *tmdbapi.Client, imdbID string, mediaType metanfo.MediaType, opts map[string]string) (*metanfo.Media, error) {
	findRes, err := c.GetFindByID(imdbID, map[string]string{
		"external_source": "imdb_id",
		"language":        p.language,
	})
	if err != nil {
		if isNotFoundError(err) {
			return nil, metanfo.ErrNotFound
		}
		return nil, fmt.Errorf("tmdb: find imdb %s: %w", imdbID, err)
	}

	tmdbID, resolvedType, err := resolveFindByID(findRes, mediaType)
	if err != nil {
		return nil, err
	}

	var media *metanfo.Media
	if resolvedType == metanfo.MediaTypeTVShow {
		media, err = p.fetchTV(ctx, c, tmdbID, opts)
	} else {
		media, err = p.fetchMovie(ctx, c, tmdbID, opts)
	}
	if err != nil {
		return nil, err
	}
	if media.IDs == nil {
		media.IDs = map[string]string{}
	}
	if media.IDs["imdb"] == "" {
		media.IDs["imdb"] = imdbID
	}
	return media, nil
}

func resolveFindByID(res *tmdbapi.FindByID, mediaType metanfo.MediaType) (int, metanfo.MediaType, error) {
	if res == nil {
		return 0, "", metanfo.ErrNotFound
	}
	switch mediaType {
	case metanfo.MediaTypeMovie:
		if len(res.MovieResults) > 0 {
			return int(res.MovieResults[0].ID), metanfo.MediaTypeMovie, nil
		}
		return 0, "", metanfo.ErrNotFound
	case metanfo.MediaTypeTVShow:
		if len(res.TvResults) > 0 {
			return int(res.TvResults[0].ID), metanfo.MediaTypeTVShow, nil
		}
		return 0, "", metanfo.ErrNotFound
	case "":
		if len(res.MovieResults) > 0 {
			return int(res.MovieResults[0].ID), metanfo.MediaTypeMovie, nil
		}
		if len(res.TvResults) > 0 {
			return int(res.TvResults[0].ID), metanfo.MediaTypeTVShow, nil
		}
		return 0, "", metanfo.ErrNotFound
	default:
		return 0, "", fmt.Errorf("tmdb: unsupported media type %q", mediaType)
	}
}

func (p *Provider) fetchMovie(ctx context.Context, c *tmdbapi.Client, numID int, opts map[string]string) (*metanfo.Media, error) {
	details, err := c.GetMovieDetails(numID, opts)
	if err != nil {
		if isNotFoundError(err) {
			return nil, metanfo.ErrNotFound
		}
		return nil, fmt.Errorf("tmdb: fetch movie %d: %w", numID, err)
	}
	media := p.mapMovie(details)
	p.applyMovieFallback(ctx, c, numID, media)
	return media, nil
}

func (p *Provider) fetchTV(ctx context.Context, c *tmdbapi.Client, numID int, opts map[string]string) (*metanfo.Media, error) {
	details, err := c.GetTVDetails(numID, opts)
	if err != nil {
		if isNotFoundError(err) {
			return nil, metanfo.ErrNotFound
		}
		return nil, fmt.Errorf("tmdb: fetch tv %d: %w", numID, err)
	}
	media := p.mapTVShow(details)
	p.applyTVFallback(ctx, c, numID, media)
	return media, nil
}

// Search queries TMDB for movies, TV shows, or both depending on mediaType.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	c, err := p.clientWithContext(ctx)
	if err != nil {
		return nil, err
	}

	opts := map[string]string{
		"language": p.language,
	}

	switch mediaType {
	case metanfo.MediaTypeMovie:
		res, err := c.GetSearchMovies(query, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: search movies: %w", err)
		}
		out := make([]metanfo.SearchResult, 0, len(res.Results))
		for _, item := range res.Results {
			out = append(out, metanfo.SearchResult{
				ID:        "tmdb:movie:" + strconv.FormatInt(item.ID, 10),
				Title:     item.Title,
				Year:      parseYear(item.ReleaseDate),
				MediaType: metanfo.MediaTypeMovie,
				PosterURL: imageURL(item.PosterPath),
				Provider:  p.Name(),
			})
		}
		return out, nil

	case metanfo.MediaTypeTVShow:
		res, err := c.GetSearchTVShow(query, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: search tv: %w", err)
		}
		out := make([]metanfo.SearchResult, 0, len(res.Results))
		for _, item := range res.Results {
			out = append(out, metanfo.SearchResult{
				ID:        "tmdb:tv:" + strconv.FormatInt(item.ID, 10),
				Title:     item.Name,
				Year:      parseYear(item.FirstAirDate),
				MediaType: metanfo.MediaTypeTVShow,
				PosterURL: imageURL(item.PosterPath),
				Provider:  p.Name(),
			})
		}
		return out, nil

	default:
		res, err := c.GetSearchMulti(query, opts)
		if err != nil {
			return nil, fmt.Errorf("tmdb: search multi: %w", err)
		}
		out := make([]metanfo.SearchResult, 0, len(res.Results))
		for _, item := range res.Results {
			switch item.MediaType {
			case "movie":
				out = append(out, metanfo.SearchResult{
					ID:        "tmdb:movie:" + strconv.FormatInt(item.ID, 10),
					Title:     item.Title,
					Year:      parseYear(item.ReleaseDate),
					MediaType: metanfo.MediaTypeMovie,
					PosterURL: imageURL(item.PosterPath),
					Provider:  p.Name(),
				})
			case "tv":
				out = append(out, metanfo.SearchResult{
					ID:        "tmdb:tv:" + strconv.FormatInt(item.ID, 10),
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

func (p *Provider) clientWithContext(ctx context.Context) (*tmdbapi.Client, error) {
	var base http.Client
	if p.httpClient != nil {
		base = *p.httpClient
	}
	base.Transport = &contextRoundTripper{
		ctx:  ctx,
		base: base.Transport,
	}
	return initTMDBClient(p.apiKey, &base)
}

func initTMDBClient(key string, hc *http.Client) (*tmdbapi.Client, error) {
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
		return nil, err
	}
	c.SetClientAutoRetry()
	if hc != nil {
		c.SetClientConfig(*hc)
	}
	return c, nil
}

type contextRoundTripper struct {
	ctx  context.Context
	base http.RoundTripper
}

func (rt *contextRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req.Clone(rt.ctx))
}

func (p *Provider) needsFallback(m *metanfo.Media) bool {
	if p.fallbackLanguage == "" || strings.EqualFold(p.language, p.fallbackLanguage) {
		return false
	}
	return m.Plot == "" || m.Title == ""
}

func (p *Provider) applyMovieFallback(ctx context.Context, c *tmdbapi.Client, id int, m *metanfo.Media) {
	if !p.needsFallback(m) || ctx.Err() != nil {
		return
	}
	fb, err := c.GetMovieDetails(id, map[string]string{"language": p.fallbackLanguage})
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

func (p *Provider) applyTVFallback(ctx context.Context, c *tmdbapi.Client, id int, m *metanfo.Media) {
	if !p.needsFallback(m) || ctx.Err() != nil {
		return
	}
	fb, err := c.GetTVDetails(id, map[string]string{"language": p.fallbackLanguage})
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
	} else if r.MovieExternalIDsAppend != nil && r.MovieExternalIDs != nil && r.MovieExternalIDs.IMDbID != "" {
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
		cast      []metanfo.Person
		clearLogo string
	)

	if r.MovieCreditsAppend != nil && r.Credits.MovieCredits != nil {
		cast = make([]metanfo.Person, 0, len(r.Credits.MovieCredits.Cast)+len(r.Credits.MovieCredits.Crew))
		for _, c := range r.Credits.MovieCredits.Cast {
			if name := strings.TrimSpace(c.Name); name != "" {
				cast = append(cast, metanfo.Person{
					Name:  name,
					Role:  strings.TrimSpace(c.Character),
					Thumb: imageURL(c.ProfilePath),
				})
			}
		}
		seenDirectors := make(map[string]struct{})
		for _, c := range r.Credits.MovieCredits.Crew {
			name := strings.TrimSpace(c.Name)
			if name == "" {
				continue
			}
			if c.Job == "Director" {
				if _, dup := seenDirectors[name]; !dup {
					seenDirectors[name] = struct{}{}
					directors = append(directors, name)
				}
			}
			cast = append(cast, metanfo.Person{
				Name:  name,
				Role:  strings.TrimSpace(c.Job),
				Thumb: imageURL(c.ProfilePath),
			})
		}
	}

	if r.MovieImagesAppend != nil && r.Images != nil && len(r.Images.Logos) > 0 {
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
		Cast:          cast,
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
	if r.TVExternalIDsAppend != nil && r.TVExternalIDs != nil && r.TVExternalIDs.IMDbID != "" {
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
		directors []string
		cast      []metanfo.Person
		clearLogo string
	)
	if len(r.EpisodeRunTime) > 0 {
		runtime = r.EpisodeRunTime[0]
	}

	seenDirectors := make(map[string]struct{})
	addDirector := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, dup := seenDirectors[name]; dup {
			return
		}
		seenDirectors[name] = struct{}{}
		directors = append(directors, name)
	}
	for _, c := range r.CreatedBy {
		addDirector(c.Name)
	}

	if r.TVCreditsAppend != nil && r.Credits.TVCredits != nil {
		cast = make([]metanfo.Person, 0, len(r.Credits.TVCredits.Cast)+len(r.Credits.TVCredits.Crew))
		for _, c := range r.Credits.TVCredits.Cast {
			if name := strings.TrimSpace(c.Name); name != "" {
				cast = append(cast, metanfo.Person{
					Name:  name,
					Role:  strings.TrimSpace(c.Character),
					Thumb: imageURL(c.ProfilePath),
				})
			}
		}
		for _, c := range r.Credits.TVCredits.Crew {
			name := strings.TrimSpace(c.Name)
			if name == "" {
				continue
			}
			if c.Job == "Director" {
				addDirector(name)
			}
			cast = append(cast, metanfo.Person{
				Name:  name,
				Role:  strings.TrimSpace(c.Job),
				Thumb: imageURL(c.ProfilePath),
			})
		}
	}

	if r.TVImagesAppend != nil && r.TVImagesAppend.Images != nil && len(r.TVImagesAppend.Images.Logos) > 0 {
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
		Directors:     directors,
		Cast:          cast,
		Artworks: metanfo.Artworks{
			Poster:    imageURL(r.PosterPath),
			Fanart:    imageURL(r.BackdropPath),
			ClearLogo: clearLogo,
		},
	}
}

func isNotFoundError(err error) bool {
	var apiErr tmdbapi.Error
	if errors.As(err, &apiErr) && apiErr.StatusCode == tmdbStatusNotFound {
		return true
	}
	var apiErrPtr *tmdbapi.Error
	if errors.As(err, &apiErrPtr) && apiErrPtr != nil && apiErrPtr.StatusCode == tmdbStatusNotFound {
		return true
	}
	return false
}

func imageURL(path string) string {
	if path == "" {
		return ""
	}
	return tmdbapi.GetImageURL(path, tmdbapi.Original)
}

func extractIMDbID(raw string) string {
	m := imdbPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) == 2 {
		return strings.ToLower(m[1])
	}
	return ""
}

func extractID(raw string) (string, metanfo.MediaType) {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(raw); len(m) == 3 {
		switch strings.ToLower(m[1]) {
		case "movie":
			return m[2], metanfo.MediaTypeMovie
		case "tv", "tvshow", "series":
			return m[2], metanfo.MediaTypeTVShow
		default:
			return m[2], ""
		}
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 3 {
		if strings.EqualFold(m[1], "tv") {
			return m[2], metanfo.MediaTypeTVShow
		}
		return m[2], metanfo.MediaTypeMovie
	}
	return "", ""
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
