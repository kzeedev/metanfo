// Package anilist implements a metanfo.Provider backed by the AniList GraphQL API.
package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kzeedev/metanfo"
)

const (
	defaultBaseURL   = "https://graphql.anilist.co"
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	urlPattern    = regexp.MustCompile(`(?i)anilist\.co/anime/(\d+)`)
	prefixPattern = regexp.MustCompile(`(?i)^(?:anilist|al):(\d+)$`)
	brPattern     = regexp.MustCompile(`(?i)<br\s*/?>`)
	tagPattern    = regexp.MustCompile(`<[^>]+>`)
)

const (
	queryMediaByID = `query ($id: Int) {
  Media(id: $id, type: ANIME) {
    id
    idMal
    format
    title {
      romaji
      english
      native
    }
    description(asHtml: false)
    seasonYear
    startDate {
      year
    }
    averageScore
    meanScore
    popularity
    duration
    genres
    countryOfOrigin
    coverImage {
      extraLarge
      large
    }
    bannerImage
    staff(sort: [RELEVANCE], perPage: 25) {
      edges {
        role
        node {
          name {
            full
          }
          image {
            large
          }
        }
      }
    }
    characters(sort: [ROLE, RELEVANCE], perPage: 25) {
      edges {
        role
        node {
          name {
            full
          }
        }
        voiceActors(language: JAPANESE, sort: [RELEVANCE]) {
          name {
            full
          }
          image {
            large
          }
        }
      }
    }
  }
}`

	querySearch = `query ($search: String, $formats: [MediaFormat]) {
  Page(page: 1, perPage: 20) {
    media(search: $search, type: ANIME, format_in: $formats) {
      id
      format
      title {
        romaji
        english
        native
      }
      seasonYear
      startDate {
        year
      }
      coverImage {
        extraLarge
        large
      }
    }
  }
}`
)

// Option configures an AniList Provider created by New.
type Option func(*Provider)

// Provider fetches anime movie and series metadata from AniList.
type Provider struct {
	baseURL    string
	userAgent  string
	httpClient *http.Client
}

// New creates an AniList Provider targeting the public GraphQL endpoint.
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

// WithHTTPClient sets the HTTP client used for AniList GraphQL requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the AniList GraphQL endpoint URL.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithUserAgent sets the User-Agent header sent with AniList requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("anilist").
func (p *Provider) Name() string {
	return "anilist"
}

// CanHandleID reports whether id is an "anilist:<id>", "al:<id>", or anilist.co/anime/<id> URL.
func (p *Provider) CanHandleID(id string) bool {
	return extractID(id) > 0
}

// Fetch retrieves anime metadata from AniList by ID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	numID := extractID(id)
	if numID <= 0 {
		return nil, metanfo.ErrUnsupportedID
	}

	var data mediaDetailData
	if err := p.postGraphQL(ctx, queryMediaByID, map[string]any{"id": numID}, &data); err != nil {
		return nil, err
	}
	if data.Media == nil || data.Media.ID == 0 {
		return nil, metanfo.ErrNotFound
	}

	m := data.Media
	resolvedType := mediaType
	if resolvedType == "" {
		resolvedType = mapFormat(m.Format)
	}

	ids := map[string]string{
		"anilist": strconv.Itoa(m.ID),
	}
	if m.IDMal > 0 {
		ids["mal"] = strconv.Itoa(m.IDMal)
	}

	year := m.SeasonYear
	if year == 0 {
		year = m.StartDate.Year
	}

	score := m.AverageScore
	if score == 0 {
		score = m.MeanScore
	}
	rating := float64(score) / 10.0

	var countries []string
	if c := mapCountry(m.CountryOfOrigin); c != "" {
		countries = []string{c}
	}

	banner := strings.TrimSpace(m.BannerImage)

	return &metanfo.Media{
		IDs:           ids,
		Type:          resolvedType,
		Title:         firstNonEmpty(m.Title.English, m.Title.Romaji, m.Title.Native),
		OriginalTitle: firstNonEmpty(m.Title.Native, m.Title.Romaji),
		Year:          year,
		Plot:          cleanDescription(m.Description),
		Rating:        rating,
		Votes:         m.Popularity,
		Runtime:       m.Duration,
		Genres:        trimStrings(m.Genres),
		Countries:     countries,
		Directors:     extractDirectors(m.Staff.Edges),
		Cast:          extractCast(m.Characters.Edges, m.Staff.Edges),
		Artworks: metanfo.Artworks{
			Poster: firstNonEmpty(m.CoverImage.ExtraLarge, m.CoverImage.Large),
			Fanart: banner,
			Banner: banner,
		},
	}, nil
}

// Search queries AniList for anime matching query, optionally filtered by mediaType.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	vars := map[string]any{
		"search": query,
	}
	switch mediaType {
	case metanfo.MediaTypeMovie:
		vars["formats"] = []string{"MOVIE"}
	case metanfo.MediaTypeTVShow:
		vars["formats"] = []string{"TV", "TV_SHORT", "OVA", "ONA", "SPECIAL"}
	}

	var data searchData
	if err := p.postGraphQL(ctx, querySearch, vars, &data); err != nil {
		return nil, err
	}

	results := make([]metanfo.SearchResult, 0, len(data.Page.Media))
	for _, item := range data.Page.Media {
		if item.ID == 0 {
			continue
		}
		itemType := mapFormat(item.Format)
		if mediaType != "" && itemType != mediaType {
			continue
		}
		year := item.SeasonYear
		if year == 0 {
			year = item.StartDate.Year
		}
		results = append(results, metanfo.SearchResult{
			ID:        "anilist:" + strconv.Itoa(item.ID),
			Title:     firstNonEmpty(item.Title.English, item.Title.Romaji, item.Title.Native),
			Year:      year,
			MediaType: itemType,
			PosterURL: firstNonEmpty(item.CoverImage.ExtraLarge, item.CoverImage.Large),
			Provider:  p.Name(),
		})
	}

	return results, nil
}

func (p *Provider) postGraphQL(ctx context.Context, query string, variables map[string]any, out any) error {
	bodyBytes, err := json.Marshal(graphQLRequest{
		Query:     query,
		Variables: variables,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", p.userAgent)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return metanfo.ErrNotFound
	}

	var env graphQLResponse
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("anilist: unexpected status %d", resp.StatusCode)
		}
		return err
	}

	if len(env.Errors) > 0 {
		first := env.Errors[0]
		if first.Status == http.StatusNotFound {
			return metanfo.ErrNotFound
		}
		msg := strings.TrimSpace(first.Message)
		if msg == "" {
			msg = fmt.Sprintf("unexpected status %d", resp.StatusCode)
		}
		return fmt.Errorf("anilist: %s", msg)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("anilist: unexpected status %d", resp.StatusCode)
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return metanfo.ErrNotFound
	}

	return json.Unmarshal(env.Data, out)
}

func extractID(raw string) int {
	raw = strings.TrimSpace(raw)
	if m := prefixPattern.FindStringSubmatch(raw); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if m := urlPattern.FindStringSubmatch(raw); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}

func mapFormat(format string) metanfo.MediaType {
	if strings.EqualFold(strings.TrimSpace(format), "MOVIE") {
		return metanfo.MediaTypeMovie
	}
	return metanfo.MediaTypeTVShow
}

func mapCountry(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "":
		return ""
	case "JP":
		return "Japan"
	case "CN":
		return "China"
	case "KR":
		return "South Korea"
	case "TW":
		return "Taiwan"
	default:
		return strings.ToUpper(strings.TrimSpace(code))
	}
}

func cleanDescription(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	s := brPattern.ReplaceAllString(raw, "\n")
	s = tagPattern.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}
	return strings.Join(cleaned, "\n")
}

func trimStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if trimmed := strings.TrimSpace(it); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func extractDirectors(edges []staffEdge) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, e := range edges {
		role := strings.ToLower(strings.TrimSpace(e.Role))
		if role != "director" && role != "chief director" && role != "series director" && !strings.HasPrefix(role, "director (") {
			continue
		}
		name := strings.TrimSpace(e.Node.Name.Full)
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

func extractCast(charEdges []characterEdge, staffEdges []staffEdge) []metanfo.Person {
	var out []metanfo.Person
	seen := make(map[string]struct{})
	add := func(name, role, thumb string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		role = strings.TrimSpace(role)
		key := name + "\x00" + role
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		out = append(out, metanfo.Person{
			Name:  name,
			Role:  role,
			Thumb: strings.TrimSpace(thumb),
		})
	}

	for _, e := range charEdges {
		if len(e.VoiceActors) == 0 {
			continue
		}
		va := e.VoiceActors[0]
		add(va.Name.Full, e.Node.Name.Full, va.Image.Large)
	}
	for _, e := range staffEdges {
		add(e.Node.Name.Full, e.Role, e.Node.Image.Large)
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type graphQLRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type graphQLResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
		Status  int    `json:"status"`
	} `json:"errors"`
}

type mediaTitle struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
	Native  string `json:"native"`
}

type fuzzyDate struct {
	Year int `json:"year"`
}

type coverImage struct {
	ExtraLarge string `json:"extraLarge"`
	Large      string `json:"large"`
}

type staffEdge struct {
	Role string `json:"role"`
	Node struct {
		Name struct {
			Full string `json:"full"`
		} `json:"name"`
		Image struct {
			Large string `json:"large"`
		} `json:"image"`
	} `json:"node"`
}

type characterEdge struct {
	Role string `json:"role"`
	Node struct {
		Name struct {
			Full string `json:"full"`
		} `json:"name"`
	} `json:"node"`
	VoiceActors []struct {
		Name struct {
			Full string `json:"full"`
		} `json:"name"`
		Image struct {
			Large string `json:"large"`
		} `json:"image"`
	} `json:"voiceActors"`
}

type mediaItem struct {
	ID              int        `json:"id"`
	IDMal           int        `json:"idMal"`
	Format          string     `json:"format"`
	Title           mediaTitle `json:"title"`
	Description     string     `json:"description"`
	SeasonYear      int        `json:"seasonYear"`
	StartDate       fuzzyDate  `json:"startDate"`
	AverageScore    int        `json:"averageScore"`
	MeanScore       int        `json:"meanScore"`
	Popularity      int        `json:"popularity"`
	Duration        int        `json:"duration"`
	Genres          []string   `json:"genres"`
	CountryOfOrigin string     `json:"countryOfOrigin"`
	CoverImage      coverImage `json:"coverImage"`
	BannerImage     string     `json:"bannerImage"`
	Staff           struct {
		Edges []staffEdge `json:"edges"`
	} `json:"staff"`
	Characters struct {
		Edges []characterEdge `json:"edges"`
	} `json:"characters"`
}

type mediaDetailData struct {
	Media *mediaItem `json:"Media"`
}

type searchData struct {
	Page struct {
		Media []mediaItem `json:"media"`
	} `json:"Page"`
}
