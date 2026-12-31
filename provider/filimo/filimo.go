// Package filimo implements a metanfo.Provider backed by the Filimo REST API.
package filimo

import (
	"context"
	"encoding/json"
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
	defaultBaseURL   = "https://www.filimo.com/api/fa/v1"
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	urlPattern    = regexp.MustCompile(`filimo\.com/[mn]/([a-zA-Z0-9]+)`)
	prefixPattern = regexp.MustCompile(`^filimo:([a-zA-Z0-9]+)$`)
)

// Option configures a Filimo Provider created by New.
type Option func(*Provider)

// Provider fetches movie and series metadata from Filimo.
type Provider struct {
	baseURL    string
	userAgent  string
	httpClient *http.Client
}

// New creates a Filimo Provider with default API base URL and HTTP settings.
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

// WithHTTPClient sets the HTTP client used for Filimo API requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the Filimo API base URL.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithUserAgent sets the User-Agent header sent with Filimo requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("filimo").
func (p *Provider) Name() string {
	return "filimo"
}

// CanHandleID reports whether id is a "filimo:<uid>" ID or a filimo.com/(m|n)/<uid> URL.
func (p *Provider) CanHandleID(id string) bool {
	return extractUID(id) != ""
}

// Fetch retrieves movie or series metadata from Filimo by UID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	uid := extractUID(id)
	if uid == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	endpoint := fmt.Sprintf("%s/movie/movie/one/uid/%s", p.baseURL, url.PathEscape(uid))

	var raw movieDetailResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	d := raw.Data.General
	crew := raw.Data.Crew
	if d.UID == "" {
		d = raw.Data.Attributes.General
		crew = raw.Data.Attributes.Crew
	}
	if d.UID == "" {
		return nil, metanfo.ErrNotFound
	}

	resolvedType := mediaType
	if resolvedType == "" {
		if d.Serial.Enable {
			resolvedType = metanfo.MediaTypeTVShow
		} else {
			resolvedType = metanfo.MediaTypeMovie
		}
	}

	ids := map[string]string{
		"filimo": d.UID,
	}
	if imdbID := strings.TrimSpace(d.IMDbID); imdbID != "" {
		ids["imdb"] = imdbID
	}

	rating := d.RateAvg.Float64()
	if rating == 0 {
		rating = raw.Data.ActionData.Rate.Movie.Average
	}
	year := d.ProduceYear.Int()
	runtime := d.Duration.Minutes()

	return &metanfo.Media{
		IDs:           ids,
		Type:          resolvedType,
		Title:         strings.TrimSpace(d.Title),
		OriginalTitle: strings.TrimSpace(d.TitleEn),
		Year:          year,
		Plot:          strings.TrimSpace(d.Descr),
		Rating:        rating,
		Runtime:       runtime,
		Genres:        extractTitles(d.Categories),
		Countries:     extractTitles(d.Countries),
		Directors:     extractDirectors(crew, d.Directors),
		Cast:          extractCast(crew),
		Artworks: metanfo.Artworks{
			Poster:    firstNonEmpty(d.Thumbnails.MovieImgB, d.Thumbnails.MovieImgM, d.Pic.MovieImgB, d.Pic.MovieImgM),
			Fanart:    d.Cover,
			ClearLogo: d.Logo,
		},
	}, nil
}

// Search queries Filimo for titles matching query, optionally filtered by mediaType.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	endpoint := fmt.Sprintf("%s/movie/movie/list/tagid/1000300/text/%s/sug/on", p.baseURL, url.PathEscape(query))

	var raw searchResponse
	if err := p.get(ctx, endpoint, &raw); err != nil {
		return nil, err
	}

	results := make([]metanfo.SearchResult, 0, len(raw.Data))
	for _, item := range raw.Data {
		itemType := metanfo.MediaTypeMovie
		if item.Serial.Enable {
			itemType = metanfo.MediaTypeTVShow
		}
		if mediaType != "" && itemType != mediaType {
			continue
		}

		year, _ := strconv.Atoi(item.ProduceYear)
		results = append(results, metanfo.SearchResult{
			ID:        "filimo:" + item.UID,
			Title:     strings.TrimSpace(item.MovieTitle),
			Year:      year,
			MediaType: itemType,
			PosterURL: firstNonEmpty(item.Pic.MovieImgB, item.Pic.MovieImgM),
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
	req.Header.Set("jsonType", "simple")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return metanfo.ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("filimo: unexpected status %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

func extractUID(raw string) string {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(strings.ToLower(raw)); len(m) == 2 {
		return raw[7:]
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func extractTitles(items []titleItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if t := strings.TrimSpace(it.Title); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func extractDirectors(crew []crewGroup, directors []namedPerson) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" {
			return
		}
		if _, dup := seen[name]; dup {
			return
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}

	for _, person := range directors {
		add(person.Name)
	}
	for _, g := range crew {
		if strings.Contains(g.PostInfo.TitleEn, "Director") || strings.Contains(g.PostInfo.Title, "کارگردان") {
			for _, person := range g.Profile {
				add(person.Name)
			}
		}
	}
	return out
}

func extractCast(crew []crewGroup) []metanfo.Person {
	var out []metanfo.Person
	for _, g := range crew {
		role := firstNonEmpty(g.PostInfo.Title, g.PostInfo.TitleEn)
		for _, person := range g.Profile {
			if name := strings.TrimSpace(person.Name); name != "" {
				out = append(out, metanfo.Person{
					Name:  name,
					Role:  role,
					Thumb: strings.TrimSpace(person.Pic),
				})
			}
		}
	}
	return out
}

type titleItem struct {
	Title string `json:"title"`
}

type serialInfo struct {
	Enable bool `json:"enable"`
}

type picInfo struct {
	MovieImgB string `json:"movie_img_b"`
	MovieImgM string `json:"movie_img_m"`
}

type namedPerson struct {
	Name string `json:"name"`
}

type crewGroup struct {
	PostInfo struct {
		Title   string `json:"title"`
		TitleEn string `json:"title_en"`
	} `json:"post_info"`
	Profile []struct {
		Name string `json:"name"`
		Pic  string `json:"pic"`
	} `json:"profile"`
}

type flexibleNumber struct {
	value float64
}

func (n *flexibleNumber) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		n.value = 0
		return nil
	}

	var number json.Number
	if err := json.Unmarshal(data, &number); err == nil {
		value, err := number.Float64()
		if err == nil {
			n.value = value
			return nil
		}
	}

	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		n.value = 0
		return nil
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return err
	}
	n.value = value
	return nil
}

func (n flexibleNumber) Float64() float64 {
	return n.value
}

func (n flexibleNumber) Int() int {
	return int(n.value)
}

type runtime struct {
	Value     int    `json:"value"`
	Text      string `json:"text"`
	isMinutes bool
}

func (r *runtime) UnmarshalJSON(data []byte) error {
	var value struct {
		Value int    `json:"value"`
		Text  string `json:"text"`
	}
	if err := json.Unmarshal(data, &value); err == nil && (value.Value != 0 || value.Text != "") {
		r.Value = value.Value
		r.Text = value.Text
		r.isMinutes = false
		return nil
	}

	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil
	}
	r.Value, _ = strconv.Atoi(fields[0])
	r.Text = text
	r.isMinutes = true
	return nil
}

func (r runtime) Minutes() int {
	if r.Value <= 0 {
		return 0
	}
	if r.isMinutes {
		return r.Value
	}
	return r.Value / 60
}

type movieDetailResponse struct {
	Data struct {
		General    generalInfo `json:"General"`
		Crew       []crewGroup `json:"Crew"`
		ActionData struct {
			Rate struct {
				Movie struct {
					Average float64 `json:"average"`
				} `json:"movie"`
			} `json:"rate"`
		} `json:"action_data"`
		Attributes struct {
			General generalInfo `json:"General"`
			Crew    []crewGroup `json:"Crew"`
		} `json:"attributes"`
	} `json:"data"`
}

type generalInfo struct {
	UID         string         `json:"uid"`
	Title       string         `json:"title"`
	TitleEn     string         `json:"title_en"`
	Descr       string         `json:"descr"`
	ProduceYear flexibleNumber `json:"pro_year"`
	Duration    runtime        `json:"duration"`
	RateAvg     flexibleNumber `json:"rate_avrage"`
	IMDbID      string         `json:"imdb_id"`
	Cover       string         `json:"cover"`
	Logo        string         `json:"movie_logo"`
	Serial      serialInfo     `json:"serial"`
	Pic         picInfo        `json:"pic"`
	Thumbnails  picInfo        `json:"thumbnails"`
	Categories  []titleItem    `json:"categories"`
	Countries   []titleItem    `json:"countries"`
	Directors   []namedPerson  `json:"director"`
}

type searchResponse struct {
	Data []struct {
		UID         string     `json:"uid"`
		MovieTitle  string     `json:"movie_title"`
		ProduceYear string     `json:"pro_year"`
		Serial      serialInfo `json:"serial"`
		Pic         picInfo    `json:"pic"`
	} `json:"data"`
}
