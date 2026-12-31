// Package tamashakhoneh implements a metanfo.Provider for Tamashakhoneh,
// supporting both tmk.ir (default) and tamashakhoneh.ir domains.
package tamashakhoneh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kzeedev/metanfo"
)

const (
	// DomainTMK is the default Tamashakhoneh domain.
	DomainTMK = "tmk.ir"
	// DomainTamashakhoneh is the legacy Tamashakhoneh domain.
	DomainTamashakhoneh = "tamashakhoneh.ir"

	defaultBaseURL    = "https://api." + DomainTMK
	defaultUserAgent  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	defaultXUserAgent = "web-Chrome,131,direct,4.1.1"
)

var (
	urlPattern    = regexp.MustCompile(`(?i)(?:tamashakhoneh|tmk)\.ir/(movies|series)/(\d+)`)
	prefixPattern = regexp.MustCompile(`(?i)^(?:tamashakhoneh|tmk):(\d+)$`)
)

// Option configures a Tamashakhoneh Provider created by New.
type Option func(*Provider)

// Provider fetches movie and series metadata from Tamashakhoneh (tmk.ir / tamashakhoneh.ir).
type Provider struct {
	baseURL    string
	userAgent  string
	httpClient *http.Client

	metaMu    sync.Mutex
	genres    map[int]string
	countries map[string]string
}

// New creates a Tamashakhoneh Provider defaulting to the tmk.ir API domain.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:   defaultBaseURL,
		userAgent: defaultUserAgent,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// WithHTTPClient sets the HTTP client used for Tamashakhoneh API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the Tamashakhoneh API base URL directly.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithDomain selects either DomainTMK ("tmk.ir") or DomainTamashakhoneh ("tamashakhoneh.ir") as the API host.
func WithDomain(domain string) Option {
	return func(p *Provider) {
		d := normalizeDomain(domain)
		if d != "" {
			p.baseURL = "https://api." + d
		}
	}
}

// WithUserAgent sets the User-Agent header sent with Tamashakhoneh requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("tamashakhoneh").
func (p *Provider) Name() string {
	return "tamashakhoneh"
}

// CanHandleID reports whether id is a "tamashakhoneh:<id>" / "tmk:<id>" ID or a tmk.ir / tamashakhoneh.ir URL.
func (p *Provider) CanHandleID(id string) bool {
	numID, _ := extractID(id)
	return numID != ""
}

// Fetch retrieves movie or series metadata from Tamashakhoneh by numeric ID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	numID, hintType := extractID(id)
	if numID == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = hintType
	}

	switch resolvedType {
	case metanfo.MediaTypeMovie:
		return p.fetchDetail(ctx, numID, metanfo.MediaTypeMovie)
	case metanfo.MediaTypeTVShow:
		return p.fetchDetail(ctx, numID, metanfo.MediaTypeTVShow)
	}

	// Series IDs on Tamashakhoneh are at most 6 digits; movie IDs are longer.
	first, second := metanfo.MediaTypeMovie, metanfo.MediaTypeTVShow
	if len(numID) <= 6 {
		first, second = metanfo.MediaTypeTVShow, metanfo.MediaTypeMovie
	}

	media, err := p.fetchDetail(ctx, numID, first)
	if err == nil {
		return media, nil
	}
	if ctx.Err() != nil || !errors.Is(err, metanfo.ErrNotFound) {
		return nil, err
	}
	return p.fetchDetail(ctx, numID, second)
}

func (p *Provider) fetchDetail(ctx context.Context, id string, mType metanfo.MediaType) (*metanfo.Media, error) {
	var endpoint string
	if mType == metanfo.MediaTypeTVShow {
		endpoint = fmt.Sprintf("%s/v5/series/%s", p.baseURL, url.PathEscape(id))
	} else {
		endpoint = fmt.Sprintf("%s/v4/movies/%s", p.baseURL, url.PathEscape(id))
	}

	var raw detailResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}
	if !raw.Success || raw.Data == nil || raw.Data.ID == 0 {
		return nil, metanfo.ErrNotFound
	}

	d := raw.Data
	ids := map[string]string{
		"tamashakhoneh": strconv.Itoa(d.ID),
	}
	imdbID := strings.TrimSpace(d.IMDbCode)
	if imdbID != "" {
		ids["imdb"] = imdbID
	}

	var rating float64
	if imdbID != "" && d.IMDbRank > 0 {
		rating = d.IMDbRank
	} else if d.EpizodRankFloat > 0 {
		rating = d.EpizodRankFloat
	} else if d.EpizodRank > 0 {
		rating = d.EpizodRank
	} else if d.IMDbRank > 0 {
		rating = d.IMDbRank
	}

	votes := d.Like + d.Dislike
	genres := p.resolveGenres(ctx, d.Genres)
	countries := p.resolveCountries(ctx, firstNonEmpty(d.CountryCode, d.Country))
	directors, cast := splitCasts(d.Casts)

	return &metanfo.Media{
		IDs:           ids,
		Type:          mType,
		Title:         firstNonEmpty(d.TitleFa, d.TitleEn),
		OriginalTitle: strings.TrimSpace(d.TitleEn),
		Year:          d.PublishDate,
		Plot:          firstNonEmpty(d.Description, d.DescriptionEn),
		Rating:        rating,
		Votes:         votes,
		Runtime:       d.MovieLength,
		Genres:        genres,
		Countries:     countries,
		Directors:     directors,
		Cast:          cast,
		Artworks: metanfo.Artworks{
			Poster:    strings.TrimSpace(d.PosterPath),
			Fanart:    strings.TrimSpace(d.CoverPath),
			ClearLogo: strings.TrimSpace(d.LogoPath),
		},
	}, nil
}

// Search queries Tamashakhoneh for movies and series matching query.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	params := url.Values{}
	params.Set("text", query)
	params.Set("limit", "20")
	params.Set("page", "1")
	switch mediaType {
	case metanfo.MediaTypeMovie:
		params.Set("type", "movies")
	case metanfo.MediaTypeTVShow:
		params.Set("type", "series")
	}

	endpoint := fmt.Sprintf("%s/v4/search?%s", p.baseURL, params.Encode())

	var raw searchResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}
	if !raw.Success {
		return nil, nil
	}

	results := make([]metanfo.SearchResult, 0, len(raw.Data))
	for _, item := range raw.Data {
		if item.ID == 0 {
			continue
		}
		itemType := metanfo.MediaTypeMovie
		if item.IsSeries != 0 {
			itemType = metanfo.MediaTypeTVShow
		}
		if mediaType != "" && itemType != mediaType {
			continue
		}

		results = append(results, metanfo.SearchResult{
			ID:        "tamashakhoneh:" + strconv.Itoa(item.ID),
			Title:     firstNonEmpty(item.TitleFa, item.TitleEn),
			Year:      item.PublishDate,
			MediaType: itemType,
			PosterURL: strings.TrimSpace(item.PosterPath),
			Provider:  p.Name(),
		})
	}

	return results, nil
}

func (p *Provider) get(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", p.userAgent)
	req.Header.Set("x-platform", "0")
	req.Header.Set("x-user-agent", defaultXUserAgent)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return metanfo.ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tamashakhoneh: unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

func (p *Provider) resolveGenres(ctx context.Context, ids []int) []string {
	if len(ids) == 0 {
		return nil
	}

	genreMap := p.loadGenres(ctx)
	if len(genreMap) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		name := genreMap[id]
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func (p *Provider) loadGenres(ctx context.Context) map[int]string {
	p.metaMu.Lock()
	if p.genres != nil {
		m := p.genres
		p.metaMu.Unlock()
		return m
	}
	p.metaMu.Unlock()

	var raw genresResponse
	if err := p.get(ctx, p.baseURL+"/v4/utility/genres", &raw); err != nil || !raw.Success {
		return nil
	}

	m := make(map[int]string, len(raw.Data))
	for _, g := range raw.Data {
		if name := firstNonEmpty(g.Name, g.NameEn); name != "" {
			m[g.ID] = name
		}
	}

	p.metaMu.Lock()
	p.genres = m
	p.metaMu.Unlock()
	return m
}

func (p *Provider) resolveCountries(ctx context.Context, code string) []string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil
	}

	countryMap := p.loadCountries(ctx)
	if name := countryMap[code]; name != "" {
		return []string{name}
	}
	return []string{code}
}

func (p *Provider) loadCountries(ctx context.Context) map[string]string {
	p.metaMu.Lock()
	if p.countries != nil {
		m := p.countries
		p.metaMu.Unlock()
		return m
	}
	p.metaMu.Unlock()

	var raw countriesResponse
	if err := p.get(ctx, p.baseURL+"/v4/utility/countries", &raw); err != nil || !raw.Success {
		return nil
	}

	m := make(map[string]string, len(raw.Data))
	for _, c := range raw.Data {
		cc := strings.ToUpper(strings.TrimSpace(c.CountryCode))
		if cc == "" {
			continue
		}
		if name := firstNonEmpty(c.CountryFa, c.CountryEn); name != "" {
			m[cc] = name
		}
	}

	p.metaMu.Lock()
	p.countries = m
	p.metaMu.Unlock()
	return m
}

func normalizeDomain(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	d = strings.TrimPrefix(d, "www.")
	d = strings.TrimPrefix(d, "api.")
	d = strings.TrimRight(d, "/")
	switch d {
	case DomainTMK, DomainTamashakhoneh:
		return d
	default:
		return ""
	}
}

func extractID(raw string) (string, metanfo.MediaType) {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1], ""
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 3 {
		if strings.EqualFold(m[1], "series") {
			return m[2], metanfo.MediaTypeTVShow
		}
		return m[2], metanfo.MediaTypeMovie
	}
	return "", ""
}

func splitCasts(casts []castItem) (directors []string, cast []metanfo.Person) {
	for _, c := range casts {
		name := firstNonEmpty(c.FullNameFa, c.FullNameEn)
		if name == "" {
			continue
		}
		roleEn := strings.ToLower(strings.TrimSpace(c.CastRole.En))
		roleFa := strings.TrimSpace(c.CastRole.Fa)

		if roleEn == "director" || strings.Contains(roleFa, "کارگردان") || (roleEn == "" && roleFa == "" && c.Role == 1) {
			directors = append(directors, name)
		}

		role := firstNonEmpty(roleFa, c.CastRole.En)
		if role == "" {
			switch c.Role {
			case 1:
				role = "کارگردان"
			case 0:
				role = "بازیگر"
			}
		}

		thumb := strings.TrimSpace(c.ProfilePicture)
		if strings.HasSuffix(thumb, "/casts/000000") {
			thumb = ""
		}
		cast = append(cast, metanfo.Person{
			Name:  name,
			Role:  role,
			Thumb: thumb,
		})
	}
	return directors, cast
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type castItem struct {
	Role           int    `json:"role"`
	FullNameFa     string `json:"fullname_fa"`
	FullNameEn     string `json:"fullname_en"`
	ProfilePicture string `json:"profile_picture"`
	CastRole       struct {
		Fa string `json:"fa"`
		En string `json:"en"`
	} `json:"cast_role"`
}

type detailItem struct {
	ID              int        `json:"id"`
	TitleFa         string     `json:"title_fa"`
	TitleEn         string     `json:"title_en"`
	Description     string     `json:"description"`
	DescriptionEn   string     `json:"description_en"`
	PosterPath      string     `json:"poster_path"`
	CoverPath       string     `json:"cover_path"`
	LogoPath        string     `json:"logo_path"`
	PublishDate     int        `json:"publish_date"`
	EpizodRank      float64    `json:"epizod_rank"`
	EpizodRankFloat float64    `json:"epizod_rank_float"`
	IMDbRank        float64    `json:"imdb_rank"`
	IMDbCode        string     `json:"imdb_code"`
	Country         string     `json:"country"`
	CountryCode     string     `json:"country_code"`
	MovieLength     int        `json:"movie_length"`
	Genres          []int      `json:"genres"`
	Casts           []castItem `json:"casts"`
	Like            int        `json:"like"`
	Dislike         int        `json:"dislike"`
}

type detailResponse struct {
	Success bool        `json:"success"`
	Message string      `json:"message"`
	Data    *detailItem `json:"data"`
}

type searchResponse struct {
	Success bool `json:"success"`
	Data    []struct {
		ID          int    `json:"id"`
		TitleFa     string `json:"title_fa"`
		TitleEn     string `json:"title_en"`
		PosterPath  string `json:"poster_path"`
		PublishDate int    `json:"publish_date"`
		IsSeries    int    `json:"is_series"`
	} `json:"data"`
}

type genresResponse struct {
	Success bool `json:"success"`
	Data    []struct {
		ID     int    `json:"id"`
		Name   string `json:"name"`
		NameEn string `json:"name_en"`
	} `json:"data"`
}

type countriesResponse struct {
	Success bool `json:"success"`
	Data    []struct {
		CountryCode string `json:"country_code"`
		CountryEn   string `json:"country_en"`
		CountryFa   string `json:"country_fa"`
	} `json:"data"`
}
