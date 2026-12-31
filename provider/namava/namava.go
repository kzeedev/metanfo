// Package namava implements a metanfo.Provider backed by the Namava REST API.
package namava

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kzeedev/metanfo"
)

const (
	defaultBaseURL      = "https://www.namava.ir/api"
	defaultImageBaseURL = "https://static.namava.ir"
	defaultUserAgent    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	urlPattern      = regexp.MustCompile(`namava\.ir/(movie|series)/(\d+)`)
	prefixPattern   = regexp.MustCompile(`^namava:(\d+)$`)
	blockEndPattern = regexp.MustCompile(`(?i)</(?:p|div|li|h[1-6])>|<br\s*/?>`)
	htmlTagPattern  = regexp.MustCompile(`<[^>]+>`)
)

// Option configures a Namava Provider created by New.
type Option func(*Provider)

// Provider fetches movie and series metadata from Namava.
type Provider struct {
	baseURL      string
	imageBaseURL string
	userAgent    string
	httpClient   *http.Client
}

// New creates a Namava Provider with default API, image CDN, and HTTP settings.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:      defaultBaseURL,
		imageBaseURL: defaultImageBaseURL,
		userAgent:    defaultUserAgent,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// WithHTTPClient sets the HTTP client used for Namava API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the Namava API base URL.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithImageBaseURL overrides the CDN base URL used to resolve relative image paths.
func WithImageBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.imageBaseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithUserAgent sets the User-Agent header sent with Namava requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("namava").
func (p *Provider) Name() string {
	return "namava"
}

// CanHandleID reports whether id is a "namava:<id>" ID or a namava.ir/(movie|series)/<id> URL.
func (p *Provider) CanHandleID(id string) bool {
	numID, _ := extractID(id)
	return numID != ""
}

// Fetch retrieves movie or series metadata from Namava by numeric ID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	numID, hintType := extractID(id)
	if numID == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = hintType
	}

	if resolvedType == metanfo.MediaTypeTVShow {
		return p.fetchByEndpoint(ctx, numID, "single-series", metanfo.MediaTypeTVShow)
	}

	media, err := p.fetchByEndpoint(ctx, numID, "single-movie", metanfo.MediaTypeMovie)
	if err == nil {
		return media, nil
	}

	if resolvedType == "" && ctx.Err() == nil && errors.Is(err, metanfo.ErrNotFound) {
		return p.fetchByEndpoint(ctx, numID, "single-series", metanfo.MediaTypeTVShow)
	}

	return nil, err
}

func (p *Provider) fetchByEndpoint(ctx context.Context, id, kind string, mType metanfo.MediaType) (*metanfo.Media, error) {
	endpoint := fmt.Sprintf("%s/v2.0/medias/%s/%s", p.baseURL, url.PathEscape(id), kind)

	var raw detailEnvelope
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	if !raw.Succeeded || raw.Result.ID == 0 {
		return nil, metanfo.ErrNotFound
	}

	r := raw.Result
	ids := map[string]string{
		"namava": strconv.Itoa(r.ID),
	}
	if imdbID := strings.TrimSpace(r.IMDbID); imdbID != "" {
		ids["imdb"] = imdbID
	}

	rating, _ := strconv.ParseFloat(strings.TrimSpace(r.IMDb), 64)

	var directors []string
	var cast []metanfo.Person
	for _, c := range r.Casts {
		name := strings.TrimSpace(c.CastName)
		if name == "" {
			continue
		}
		role := strings.TrimSpace(c.CastRole)
		if strings.EqualFold(role, "director") {
			directors = append(directors, name)
		}
		cast = append(cast, metanfo.Person{
			Name:  name,
			Role:  role,
			Thumb: p.resolveImage(c.CastImageURL),
		})
	}

	return &metanfo.Media{
		IDs:           ids,
		Type:          mType,
		Title:         strings.TrimSpace(r.Caption),
		OriginalTitle: strings.TrimSpace(r.OriginalName),
		Year:          r.Year,
		Plot:          cleanHTML(firstNonEmpty(r.About, r.Story)),
		Rating:        rating,
		Runtime:       r.MediaDuration,
		Genres:        extractCategoryNames(r.Categories),
		Countries:     extractCountryNames(r.CountryProducers),
		Directors:     directors,
		Cast:          cast,
		Artworks: metanfo.Artworks{
			Poster:    p.resolveImage(r.ImageURL),
			Fanart:    p.resolveImage(firstNonEmpty(r.CoverLandscape, r.CoverPortrait)),
			ClearLogo: p.resolveImage(r.LogoImageURL),
		},
	}, nil
}

// Search queries Namava's advance search API for titles matching query.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	searchType := "all"
	switch mediaType {
	case metanfo.MediaTypeMovie:
		searchType = "movie"
	case metanfo.MediaTypeTVShow:
		searchType = "series"
	}

	params := url.Values{}
	params.Set("type", searchType)
	params.Set("count", "20")
	params.Set("page", "1")
	params.Set("query", query)

	endpoint := fmt.Sprintf("%s/v3.0/search/advance?%s", p.baseURL, params.Encode())

	var raw searchEnvelope
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	if !raw.Succeeded {
		return nil, nil
	}

	var results []metanfo.SearchResult
	for _, block := range raw.Result.ResultItems {
		for _, item := range block.Groups.Media.Items {
			if item.ID <= 0 {
				continue
			}
			itemType := mapType(item.Type)
			if mediaType != "" && itemType != mediaType {
				continue
			}

			year := int(item.Year)
			if year == 0 {
				year = int(item.StartProductionYear)
			}

			results = append(results, metanfo.SearchResult{
				ID:        "namava:" + strconv.Itoa(int(item.ID)),
				Title:     strings.TrimSpace(item.Name),
				Year:      year,
				MediaType: itemType,
				PosterURL: p.resolveImage(item.ImageURL),
				Provider:  p.Name(),
			})
		}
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

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return metanfo.ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("namava: unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

func (p *Provider) resolveImage(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return p.imageBaseURL + raw
}

func extractID(raw string) (string, metanfo.MediaType) {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(strings.ToLower(raw)); len(m) == 2 {
		return m[1], ""
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 3 {
		if m[1] == "series" {
			return m[2], metanfo.MediaTypeTVShow
		}
		return m[2], metanfo.MediaTypeMovie
	}
	return "", ""
}

func mapType(raw string) metanfo.MediaType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "series", "purchasableseries":
		return metanfo.MediaTypeTVShow
	default:
		return metanfo.MediaTypeMovie
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func cleanHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	s := blockEndPattern.ReplaceAllString(raw, " ")
	s = htmlTagPattern.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.Join(strings.Fields(s), " ")
}

func extractCategoryNames(items []categoryItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if name := strings.TrimSpace(it.CategoryName); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func extractCountryNames(items []countryItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if name := strings.TrimSpace(it.Name); name != "" {
			out = append(out, name)
		}
	}
	return out
}

type categoryItem struct {
	CategoryName string `json:"categoryName"`
}

type countryItem struct {
	Name string `json:"name"`
}

type castItem struct {
	CastName     string `json:"castName"`
	CastRole     string `json:"castRole"`
	CastImageURL string `json:"castImageUrl"`
}

type detailEnvelope struct {
	Succeeded bool `json:"succeeded"`
	Result    struct {
		ID               int            `json:"id"`
		Caption          string         `json:"caption"`
		OriginalName     string         `json:"originalName"`
		About            string         `json:"about"`
		Story            string         `json:"story"`
		Year             int            `json:"year"`
		MediaDuration    int            `json:"mediaDuration"`
		IMDb             string         `json:"imdb"`
		IMDbID           string         `json:"imdbId"`
		ImageURL         string         `json:"imageUrl"`
		CoverLandscape   string         `json:"coverLandscape"`
		CoverPortrait    string         `json:"coverPortrait"`
		LogoImageURL     string         `json:"logoImageUrl"`
		Categories       []categoryItem `json:"categories"`
		CountryProducers []countryItem  `json:"countryProducers"`
		Casts            []castItem     `json:"casts"`
	} `json:"result"`
}

type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		*f = flexInt(n)
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		*f = 0
		return nil
	}
	parsed, err := strconv.Atoi(text)
	if err != nil {
		return err
	}
	*f = flexInt(parsed)
	return nil
}

type searchEnvelope struct {
	Succeeded bool `json:"succeeded"`
	Result    struct {
		ResultItems []struct {
			Groups struct {
				Media struct {
					Items []struct {
						ID                  flexInt `json:"id"`
						Name                string  `json:"name"`
						Type                string  `json:"type"`
						Year                flexInt `json:"year"`
						StartProductionYear flexInt `json:"startProductionYear"`
						ImageURL            string  `json:"image_url"`
					} `json:"items"`
				} `json:"Media"`
			} `json:"groups"`
		} `json:"result_items"`
	} `json:"result"`
}
