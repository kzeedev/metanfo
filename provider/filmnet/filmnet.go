// Package filmnet implements a metanfo.Provider backed by the FilmNet v2 REST API.
package filmnet

import (
	"context"
	"encoding/json"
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
	defaultBaseURL   = "https://filmnet.ir/api-v2"
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	urlPattern      = regexp.MustCompile(`filmnet\.ir/contents/([a-zA-Z0-9_-]+)`)
	prefixPattern   = regexp.MustCompile(`^filmnet:([a-zA-Z0-9_-]+)$`)
	blockEndPattern = regexp.MustCompile(`(?i)</(?:p|div|li|h[1-6])>|<br\s*/?>`)
	htmlTagPattern  = regexp.MustCompile(`<[^>]+>`)
)

// Option configures a FilmNet Provider created by New.
type Option func(*Provider)

// Provider fetches movie and series metadata from FilmNet.
type Provider struct {
	baseURL    string
	userAgent  string
	httpClient *http.Client
}

// New creates a FilmNet Provider with default API base URL and HTTP settings.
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

// WithHTTPClient sets the HTTP client used for FilmNet API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the FilmNet API base URL.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithUserAgent sets the User-Agent header sent with FilmNet requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("filmnet").
func (p *Provider) Name() string {
	return "filmnet"
}

// CanHandleID reports whether id is a "filmnet:<id>" ID or a filmnet.ir/contents/<id> URL.
func (p *Provider) CanHandleID(id string) bool {
	return extractID(id) != ""
}

// Fetch retrieves movie or series metadata from FilmNet by short ID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	shortID := extractID(id)
	if shortID == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	endpoint := fmt.Sprintf("%s/video-contents/%s", p.baseURL, url.PathEscape(shortID))

	var raw detailResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	d, err := raw.videoContent()
	if err != nil {
		return nil, fmt.Errorf("filmnet: decode detail: %w", err)
	}
	if d.ShortID == "" && d.ID == "" {
		return nil, metanfo.ErrNotFound
	}

	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = mapType(d.Type)
	}

	fid := d.ShortID
	if fid == "" {
		fid = d.ID
	}

	ids := map[string]string{
		"filmnet": fid,
	}
	if imdbID := strings.TrimSpace(d.IMDbID); imdbID != "" {
		ids["imdb"] = imdbID
	}

	genres, countries := splitCategories(d.Categories)
	artists := d.Artists
	if len(artists) == 0 && d.ID != "" {
		artists = p.fetchArtists(ctx, d.ID)
	}
	directors, cast := splitArtists(artists)

	return &metanfo.Media{
		IDs:           ids,
		Type:          resolvedType,
		Title:         strings.TrimSpace(d.Title),
		OriginalTitle: strings.TrimSpace(d.OriginalName),
		Year:          d.Year,
		Plot:          cleanHTML(d.Summary),
		Rating:        normalizeRating(d.Rate),
		Runtime:       parseDurationMinutes(d.Duration),
		Genres:        genres,
		Countries:     countries,
		Directors:     directors,
		Cast:          cast,
		Artworks: metanfo.Artworks{
			Poster:    strings.TrimSpace(d.PosterImage.Path),
			Fanart:    strings.TrimSpace(d.CoverImage.Path),
			ClearLogo: strings.TrimSpace(d.LogoImage.Path),
		},
	}, nil
}

// Search queries FilmNet for video contents matching query, optionally filtered by mediaType.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("count", "20")
	params.Set("offset", "0")

	endpoint := fmt.Sprintf("%s/video-contents?%s", p.baseURL, params.Encode())

	var raw searchResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	items, err := raw.videoContents()
	if err != nil {
		return nil, fmt.Errorf("filmnet: decode search: %w", err)
	}

	results := make([]metanfo.SearchResult, 0, len(items))
	for _, item := range items {
		itemType := mapType(item.Type)
		if mediaType != "" && itemType != mediaType {
			continue
		}

		fid := item.ShortID
		if fid == "" {
			fid = item.ID
		}

		results = append(results, metanfo.SearchResult{
			ID:        "filmnet:" + fid,
			Title:     strings.TrimSpace(item.Title),
			Year:      item.Year,
			MediaType: itemType,
			PosterURL: strings.TrimSpace(item.PosterImage.Path),
			Provider:  p.Name(),
		})
	}

	return results, nil
}

func (p *Provider) fetchArtists(ctx context.Context, contentUUID string) []artistItem {
	endpoint := fmt.Sprintf("%s/video-contents/%s/artists", p.baseURL, url.PathEscape(contentUUID))
	var raw artistsResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil
	}
	return raw.Data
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
		return fmt.Errorf("filmnet: unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

func extractID(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(strings.ToLower(raw)); len(m) == 2 {
		return raw[8:]
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	return ""
}

func mapType(raw string) metanfo.MediaType {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "series", "season", "episode":
		return metanfo.MediaTypeTVShow
	default:
		return metanfo.MediaTypeMovie
	}
}

func parseDurationMinutes(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if parts := strings.Split(raw, ":"); len(parts) == 3 {
		h, _ := strconv.Atoi(parts[0])
		m, _ := strconv.Atoi(parts[1])
		return h*60 + m
	}
	n, _ := strconv.Atoi(raw)
	return n
}

func splitCategories(cats []categoryGroup) (genres, countries []string) {
	for _, group := range cats {
		switch strings.ToLower(strings.TrimSpace(group.Type)) {
		case "genre":
			for _, it := range group.Items {
				if t := strings.TrimSpace(it.Title); t != "" {
					genres = append(genres, t)
				}
			}
		case "territory", "country":
			for _, it := range group.Items {
				if t := strings.TrimSpace(it.Title); t != "" {
					countries = append(countries, t)
				}
			}
		}
	}
	return genres, countries
}

func splitArtists(artists []artistItem) (directors []string, cast []metanfo.Person) {
	for _, a := range artists {
		name := firstNonEmpty(a.Person.Name, a.Person.NameEn)
		if name == "" {
			continue
		}
		roleType := strings.TrimSpace(a.Role.Type)
		role := firstNonEmpty(a.PersonRole.Title, a.Role.Title, roleType)
		if strings.EqualFold(roleType, "director") || strings.EqualFold(role, "director") || strings.Contains(role, "کارگردان") {
			directors = append(directors, name)
		}
		cast = append(cast, metanfo.Person{
			Name:  name,
			Role:  role,
			Thumb: firstNonEmpty(a.Person.AvatarImage.Path, a.Person.Image.Path),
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

func normalizeRating(rate float64) float64 {
	if rate <= 0 {
		return 0
	}
	if rate > 10 {
		return rate / 10.0
	}
	return rate
}

type imageRef struct {
	Path string `json:"path"`
}

type categoryGroup struct {
	Type  string `json:"type"`
	Items []struct {
		Title string `json:"title"`
	} `json:"items"`
}

type artistRole struct {
	Type  string `json:"type"`
	Title string `json:"title"`
}

type artistItem struct {
	Role       artistRole `json:"role"`
	PersonRole artistRole `json:"person_role"`
	Person     struct {
		Name        string   `json:"name"`
		NameEn      string   `json:"name_en"`
		Image       imageRef `json:"image"`
		AvatarImage imageRef `json:"avatar_image"`
	} `json:"person"`
}

type artistsResponse struct {
	Data []artistItem `json:"data"`
}

type videoContentItem struct {
	ID           string          `json:"id"`
	ShortID      string          `json:"short_id"`
	Title        string          `json:"title"`
	OriginalName string          `json:"original_name"`
	Summary      string          `json:"summary"`
	Year         int             `json:"year"`
	Duration     string          `json:"duration"`
	Rate         float64         `json:"rate"`
	IMDbID       string          `json:"imdb_id"`
	Type         string          `json:"type"`
	PosterImage  imageRef        `json:"poster_image"`
	CoverImage   imageRef        `json:"cover_image"`
	LogoImage    imageRef        `json:"logo_image"`
	Categories   []categoryGroup `json:"categories"`
	Artists      []artistItem    `json:"artists"`
}

type detailResponse struct {
	Data json.RawMessage `json:"data"`
}

func (r detailResponse) videoContent() (videoContentItem, error) {
	var nested struct {
		VideoContent videoContentItem `json:"video_content"`
	}
	if err := json.Unmarshal(r.Data, &nested); err != nil {
		return videoContentItem{}, err
	}
	if nested.VideoContent.ShortID != "" || nested.VideoContent.ID != "" {
		return nested.VideoContent, nil
	}

	var direct videoContentItem
	if err := json.Unmarshal(r.Data, &direct); err != nil {
		return videoContentItem{}, err
	}
	return direct, nil
}

type searchResponse struct {
	Data json.RawMessage `json:"data"`
}

func (r searchResponse) videoContents() ([]videoContentItem, error) {
	trimmed := strings.TrimSpace(string(r.Data))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var items []videoContentItem
		if err := json.Unmarshal(r.Data, &items); err != nil {
			return nil, err
		}
		return items, nil
	}
	var nested struct {
		VideoContents []videoContentItem `json:"video_contents"`
	}
	if err := json.Unmarshal(r.Data, &nested); err != nil {
		return nil, err
	}
	return nested.VideoContents, nil
}
