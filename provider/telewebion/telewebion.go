// Package telewebion implements a metanfo.Provider backed by the Telewebion VOD gateway API.
package telewebion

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
	"time"

	"github.com/kzeedev/metanfo"
)

const (
	defaultBaseURL      = "https://gateway.telewebion.ir/kandoo/vod"
	defaultImageBaseURL = "https://static.telewebion.ir/vodBannerImages"
	defaultLegacyCDNURL = "https://static.telewebion.ir"
	defaultUserAgent    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	// ErrSearchDisabled is returned by Search because Telewebion's search API is not enabled.
	ErrSearchDisabled = errors.New("telewebion: search is currently disabled")

	prefixPattern = regexp.MustCompile(`(?i)^telewebion:(0x[0-9a-fA-F]+)$`)
	urlPattern    = regexp.MustCompile(`telewebion\.(?:ir|com)/(?:episode|product|vod|movie|series|program)/?(?:[^/]+/)?(0x[0-9a-fA-F]+)`)
	hexIDPattern  = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)
)

// Option configures a Telewebion Provider created by New.
type Option func(*Provider)

// Provider fetches VOD movie and series metadata from Telewebion.
type Provider struct {
	baseURL      string
	imageBaseURL string
	legacyCDNURL string
	userAgent    string
	httpClient   *http.Client
}

// New creates a Telewebion Provider with default API, CDN, and HTTP settings.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:      defaultBaseURL,
		imageBaseURL: defaultImageBaseURL,
		legacyCDNURL: defaultLegacyCDNURL,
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

// WithHTTPClient sets the HTTP client used for Telewebion API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the Telewebion VOD API base URL.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithImageBaseURL overrides the base URL used to resolve Telewebion VOD banner image IDs.
func WithImageBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.imageBaseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithLegacyCDNURL overrides the CDN base URL used to resolve root-relative image paths.
func WithLegacyCDNURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.legacyCDNURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithUserAgent sets the User-Agent header sent with Telewebion requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("telewebion").
func (p *Provider) Name() string {
	return "telewebion"
}

// CanHandleID reports whether id is a "telewebion:0x..." ID, a bare hex content ID, or a telewebion URL.
func (p *Provider) CanHandleID(id string) bool {
	return extractID(id) != ""
}

// Fetch retrieves VOD metadata from Telewebion by hex content ID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	contentID := extractID(id)
	if contentID == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	params := url.Values{}
	params.Set("content_id", contentID)
	endpoint := fmt.Sprintf("%s/content/get-content?%s", p.baseURL, params.Encode())

	var raw contentResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	if len(raw.Body.Content) == 0 {
		return nil, metanfo.ErrNotFound
	}

	c := raw.Body.Content[0]
	if c.ContentID == "" {
		return nil, metanfo.ErrNotFound
	}

	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = mapMediaType(c.ContentType, c.Format)
	}

	ids := map[string]string{
		"telewebion": c.ContentID,
	}
	if c.IMDbTT != nil {
		if tt := strings.TrimSpace(*c.IMDbTT); tt != "" {
			ids["imdb"] = tt
		}
	}

	title := strings.TrimSpace(c.PersianTitle)
	origTitle := strings.TrimSpace(c.EnglishTitle)
	plot := strings.TrimSpace(c.Story)
	if plot == "" && c.Serial != nil {
		plot = strings.TrimSpace(c.Serial.Story)
	}

	mediaBlock := c.Media
	posterRef := firstNonEmpty(mediaBlock.VerticalPoster, mediaBlock.MainBigPoster, mediaBlock.MainSmallPoster)
	fanartRef := firstNonEmpty(mediaBlock.HorizontalBigPoster, mediaBlock.HorizontalSmallPoster)
	logoRef := mediaBlock.LogoType

	return &metanfo.Media{
		IDs:           ids,
		Type:          resolvedType,
		Title:         title,
		OriginalTitle: origTitle,
		Year:          c.GregorianRelease,
		Plot:          plot,
		Rating:        parseRating(c.IMDbRank),
		Runtime:       c.Duration,
		Genres:        extractMetaTitles(c.Genres),
		Countries:     extractMetaTitles(c.Countries),
		Directors:     extractCastNames(c.Director),
		Cast:          p.extractCast(c.Actors, c.Director),
		Artworks: metanfo.Artworks{
			Poster:    p.resolveImage(posterRef),
			Fanart:    p.resolveImage(fanartRef),
			ClearLogo: p.resolveImage(logoRef),
		},
	}, nil
}

// Search always returns ErrSearchDisabled because Telewebion search is currently unavailable.
func (p *Provider) Search(_ context.Context, _ string, _ metanfo.MediaType) ([]metanfo.SearchResult, error) {
	return nil, ErrSearchDisabled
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
		return fmt.Errorf("telewebion: unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

func (p *Provider) resolveImage(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	if strings.HasPrefix(ref, "/") {
		return p.legacyCDNURL + ref
	}
	return p.imageBaseURL + "/" + ref + "/default"
}

func (p *Provider) extractCast(actors, directors []castEntry) []metanfo.Person {
	var out []metanfo.Person
	appendGroup := func(items []castEntry, fallbackRole string) {
		for _, item := range items {
			name := strings.TrimSpace(item.Person.Title)
			if name == "" {
				continue
			}
			var thumb string
			if item.Person.Image != nil {
				thumb = p.resolveImage(*item.Person.Image)
			}
			out = append(out, metanfo.Person{
				Name:  name,
				Role:  firstNonEmpty(item.Role.Title, fallbackRole),
				Thumb: thumb,
			})
		}
	}
	appendGroup(actors, "بازیگر")
	appendGroup(directors, "کارگردان")
	return out
}

func extractID(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	if hexIDPattern.MatchString(raw) {
		return raw
	}
	return ""
}

func mapMediaType(contentType string, formats []metaItem) metanfo.MediaType {
	switch strings.ToUpper(strings.TrimSpace(contentType)) {
	case "SERIAL", "SERIALPARTS", "SERIES", "EPISODE":
		return metanfo.MediaTypeTVShow
	case "MOVIE", "FILM":
		return metanfo.MediaTypeMovie
	}
	for _, f := range formats {
		if strings.Contains(f.Title, "سریال") {
			return metanfo.MediaTypeTVShow
		}
	}
	return metanfo.MediaTypeMovie
}

func extractMetaTitles(items []metaItem) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if t := strings.TrimSpace(it.Title); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func extractCastNames(items []castEntry) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if name := strings.TrimSpace(it.Person.Title); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func parseRating(raw any) float64 {
	switch v := raw.(type) {
	case float64:
		return v
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f
	default:
		return 0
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

type metaItem struct {
	ContentMetaID string `json:"content_meta_id"`
	Title         string `json:"title"`
}

type castEntry struct {
	CastID string `json:"cast_id"`
	Order  int    `json:"order"`
	Person struct {
		Title string  `json:"title"`
		Image *string `json:"image"`
	} `json:"person"`
	Role struct {
		RoleID string `json:"role_id"`
		Title  string `json:"title"`
	} `json:"role"`
}

type mediaImages struct {
	VerticalPoster        string `json:"vertical_poster"`
	HorizontalBigPoster   string `json:"horizontal_big_poster"`
	HorizontalSmallPoster string `json:"horizontal_small_poster"`
	MainBigPoster         string `json:"main_big_poster"`
	MainSmallPoster       string `json:"main_small_poster"`
	LogoType              string `json:"logo_type"`
}

type serialParent struct {
	ContentID    string      `json:"content_id"`
	ContentType  string      `json:"content_type"`
	PersianTitle string      `json:"persian_title"`
	EnglishTitle string      `json:"english_title"`
	Story        string      `json:"story"`
	Media        mediaImages `json:"media"`
}

type contentItem struct {
	ContentID        string        `json:"content_id"`
	ContentType      string        `json:"content_type"`
	PersianTitle     string        `json:"persian_title"`
	EnglishTitle     string        `json:"english_title"`
	Story            string        `json:"story"`
	Duration         int           `json:"duration"`
	GregorianRelease int           `json:"gregorian_release"`
	JalaliRelease    int           `json:"jalali_release"`
	IMDbRank         any           `json:"imdb_rank"`
	IMDbTT           *string       `json:"imdb_tt"`
	Genres           []metaItem    `json:"genres"`
	Countries        []metaItem    `json:"countries"`
	Format           []metaItem    `json:"format"`
	Director         []castEntry   `json:"director"`
	Actors           []castEntry   `json:"actors"`
	Media            mediaImages   `json:"media"`
	Serial           *serialParent `json:"serial"`
}

type contentResponse struct {
	Body struct {
		Content []contentItem `json:"content"`
	} `json:"body"`
	Message string `json:"message"`
}
