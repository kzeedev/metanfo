// Package sheyda implements a metanfo.Provider backed by the Sheyda (sheyda.tv) GraphQL API.
package sheyda

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kzeedev/metanfo"
)

const (
	defaultBaseURL   = "https://api.sheyda.tv/query"
	defaultAuthURL   = "https://mikasa.sheyda.tv/graphql"
	defaultSourceP   = "202314"
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	urlPattern    = regexp.MustCompile(`sheyda\.tv/p/([a-zA-Z0-9_-]+)`)
	prefixPattern = regexp.MustCompile(`^sheyda:([a-zA-Z0-9_-]+)$`)
)

const (
	queryGetDid = `query getDid {
  getDid {
    statusCode
    message
    data {
      did
    }
  }
}`

	queryGetProgramByUid = `query getProgramByUid($uid: String!) {
  getProgramByUid(uid: $uid) {
    status {
      message
      statusCode
    }
    data {
      program {
        id
        uid
        title
        titleEnglish
        summary
        description
        productionYear
        isSolitary
        portraitImagePath
        landscapeImagePath
        bannerImagePath
        typoGraphyImagePath
        statisticsDetails {
          totalDislikePercentage
          totalLikePercentage
          totalLovePercentage
          totalInterestCount
        }
        genres {
          name
        }
      }
      cast {
        name
        role
        artists {
          id
          fullName
          imagePath
        }
      }
      genres {
        name
      }
      solitaryEpisode {
        duration
      }
    }
  }
}`

	queryGetProgramArtistRoles = `query getProgramArtistRoles($programID: String!) {
  getProgramArtistRoles(programID: $programID) {
    status {
      message
      statusCode
    }
    data {
      rollingAs
      artist {
        id
        fullName
      }
    }
  }
}`

	querySearch = `query search($query: String!, $page: Int!) {
  search(query: $query, page: $page) {
    status {
      message
      statusCode
    }
    data {
      titleMatch {
        uid
        title
        productionYear
        isSolitary
        type
        portraitImagePath
      }
      contextMatch {
        uid
        title
        productionYear
        isSolitary
        type
        portraitImagePath
      }
    }
  }
}`
)

// Option configures a Sheyda Provider created by New.
type Option func(*Provider)

// Provider fetches movie and series metadata from sheyda.tv, automatically managing
// the device ID ("did") required by the Sheyda GraphQL API.
type Provider struct {
	baseURL    string
	authURL    string
	userAgent  string
	httpClient *http.Client

	didMu sync.Mutex
	did   string
}

// New creates a Sheyda Provider with default GraphQL, auth, and HTTP settings.
func New(opts ...Option) *Provider {
	p := &Provider{
		baseURL:   defaultBaseURL,
		authURL:   defaultAuthURL,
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

// WithHTTPClient sets the HTTP client used for Sheyda GraphQL requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(p *Provider) {
		if hc != nil {
			p.httpClient = hc
		}
	}
}

// WithBaseURL overrides the Sheyda GraphQL API endpoint URL.
func WithBaseURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.baseURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithAuthURL overrides the Sheyda auth GraphQL endpoint used to obtain device IDs.
func WithAuthURL(u string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(u); trimmed != "" {
			p.authURL = strings.TrimRight(trimmed, "/")
		}
	}
}

// WithUserAgent sets the User-Agent header sent with Sheyda requests.
func WithUserAgent(ua string) Option {
	return func(p *Provider) {
		if trimmed := strings.TrimSpace(ua); trimmed != "" {
			p.userAgent = trimmed
		}
	}
}

// Name returns the provider identifier ("sheyda").
func (p *Provider) Name() string {
	return "sheyda"
}

// CanHandleID reports whether id is a "sheyda:<uid>" ID or a sheyda.tv/p/<uid> URL.
func (p *Provider) CanHandleID(id string) bool {
	return extractUID(id) != ""
}

// Fetch retrieves movie or series metadata from Sheyda by program UID or URL.
func (p *Provider) Fetch(ctx context.Context, id string, mediaType metanfo.MediaType) (*metanfo.Media, error) {
	uid := extractUID(id)
	if uid == "" {
		return nil, metanfo.ErrUnsupportedID
	}

	var data programByUIDData
	err := p.queryAPI(ctx, "getProgramByUid", queryGetProgramByUid, map[string]any{
		"uid": uid,
	}, &data)
	if err != nil {
		return nil, err
	}

	payload := data.GetProgramByUid
	if payload.Status.StatusCode == http.StatusNotFound {
		return nil, metanfo.ErrNotFound
	}
	prog := payload.Data.Program
	if prog.UID == "" && prog.ID == "" {
		return nil, metanfo.ErrNotFound
	}

	resolvedType := mediaType
	if resolvedType == "" {
		if prog.IsSolitary {
			resolvedType = metanfo.MediaTypeMovie
		} else {
			resolvedType = metanfo.MediaTypeTVShow
		}
	}

	sid := prog.UID
	if sid == "" {
		sid = uid
	}

	ids := map[string]string{
		"sheyda": sid,
	}

	var rating float64
	var votes int
	if stats := prog.StatisticsDetails; stats != nil && stats.TotalInterestCount > 0 {
		approval := stats.TotalLikePercentage + stats.TotalLovePercentage
		if approval > 100 {
			approval = 100
		}
		if approval > 0 {
			rating = math.Round(approval) / 10.0
		}
		votes = stats.TotalInterestCount
	}

	var runtime int
	if ep := payload.Data.SolitaryEpisode; ep != nil && ep.Duration > 0 {
		runtime = ep.Duration / 60
	}

	genres := extractGenres(payload.Data.Genres)
	if len(genres) == 0 {
		genres = extractGenres(prog.Genres)
	}

	roleByID, roleByName := p.fetchArtistRoles(ctx, prog.ID)
	directors, actors := splitCast(payload.Data.Cast, roleByID, roleByName)

	return &metanfo.Media{
		IDs:           ids,
		Type:          resolvedType,
		Title:         strings.TrimSpace(prog.Title),
		OriginalTitle: strings.TrimSpace(prog.TitleEnglish),
		Year:          prog.ProductionYear,
		Plot:          firstNonEmpty(prog.Summary, prog.Description),
		Rating:        rating,
		Votes:         votes,
		Runtime:       runtime,
		Genres:        genres,
		Directors:     directors,
		Actors:        actors,
		Artworks: metanfo.Artworks{
			Poster:    strings.TrimSpace(prog.PortraitImagePath),
			Fanart:    firstNonEmpty(prog.LandscapeImagePath, prog.BannerImagePath),
			ClearLogo: strings.TrimSpace(prog.TypoGraphyImagePath),
			Banner:    strings.TrimSpace(prog.BannerImagePath),
		},
	}, nil
}

// Search queries Sheyda for programs matching query, excluding episode entries.
func (p *Provider) Search(ctx context.Context, query string, mediaType metanfo.MediaType) ([]metanfo.SearchResult, error) {
	var data searchData
	err := p.queryAPI(ctx, "search", querySearch, map[string]any{
		"query": query,
		"page":  1,
	}, &data)
	if err != nil {
		return nil, err
	}

	rawItems := make([]searchItem, 0, len(data.Search.Data.TitleMatch)+len(data.Search.Data.ContextMatch))
	rawItems = append(rawItems, data.Search.Data.TitleMatch...)
	rawItems = append(rawItems, data.Search.Data.ContextMatch...)

	seen := make(map[string]struct{}, len(rawItems))
	results := make([]metanfo.SearchResult, 0, len(rawItems))

	for _, item := range rawItems {
		if item.UID == "" || !strings.EqualFold(strings.TrimSpace(item.Type), "PROGRAM") {
			continue
		}
		if _, dup := seen[item.UID]; dup {
			continue
		}
		seen[item.UID] = struct{}{}

		itemType := metanfo.MediaTypeTVShow
		if item.IsSolitary {
			itemType = metanfo.MediaTypeMovie
		}
		if mediaType != "" && itemType != mediaType {
			continue
		}

		results = append(results, metanfo.SearchResult{
			ID:        "sheyda:" + item.UID,
			Title:     strings.TrimSpace(item.Title),
			Year:      item.ProductionYear,
			MediaType: itemType,
			PosterURL: strings.TrimSpace(item.PortraitImagePath),
			Provider:  p.Name(),
		})
	}

	return results, nil
}

func (p *Provider) fetchArtistRoles(ctx context.Context, programID string) (byID map[string]string, byName map[string]string) {
	if strings.TrimSpace(programID) == "" {
		return nil, nil
	}

	var data artistRolesData
	err := p.queryAPI(ctx, "getProgramArtistRoles", queryGetProgramArtistRoles, map[string]any{
		"programID": programID,
	}, &data)
	if err != nil || len(data.GetProgramArtistRoles.Data) == 0 {
		return nil, nil
	}

	byID = make(map[string]string, len(data.GetProgramArtistRoles.Data))
	byName = make(map[string]string, len(data.GetProgramArtistRoles.Data))
	for _, r := range data.GetProgramArtistRoles.Data {
		role := strings.TrimSpace(r.RollingAs)
		if role == "" {
			continue
		}
		if id := strings.TrimSpace(r.Artist.ID); id != "" {
			byID[id] = role
		}
		if name := strings.TrimSpace(r.Artist.FullName); name != "" {
			byName[name] = role
		}
	}
	return byID, byName
}

func (p *Provider) queryAPI(ctx context.Context, opName, query string, variables map[string]any, out any) error {
	did, err := p.ensureDID(ctx, false)
	if err != nil {
		return err
	}

	statusCode, err := p.doGraphQL(ctx, p.baseURL, did, opName, query, variables, out)
	if statusCode == http.StatusPreconditionFailed {
		did, err = p.ensureDID(ctx, true)
		if err != nil {
			return err
		}
		_, err = p.doGraphQL(ctx, p.baseURL, did, opName, query, variables, out)
		return err
	}
	return err
}

func (p *Provider) ensureDID(ctx context.Context, forceRefresh bool) (string, error) {
	p.didMu.Lock()
	defer p.didMu.Unlock()

	if !forceRefresh && p.did != "" {
		return p.did, nil
	}

	var data getDidData
	if _, err := p.doGraphQL(ctx, p.authURL, "", "getDid", queryGetDid, nil, &data); err != nil {
		return "", err
	}

	did := strings.TrimSpace(data.GetDid.Data.DID)
	if did == "" {
		return "", fmt.Errorf("sheyda: failed to obtain device id")
	}

	p.did = did
	return did, nil
}

func (p *Provider) doGraphQL(ctx context.Context, endpoint, did, opName, query string, variables map[string]any, out any) (int, error) {
	payload := graphQLRequest{
		OperationName: opName,
		Variables:     variables,
		Query:         query,
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", p.userAgent)
	req.Header.Set("x-source-p", defaultSourceP)
	if did != "" {
		req.Header.Set("did", did)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, metanfo.ErrNotFound
	}
	if resp.StatusCode == http.StatusPreconditionFailed {
		return resp.StatusCode, fmt.Errorf("sheyda: precondition failed")
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("sheyda: unexpected status %d", resp.StatusCode)
	}

	var env graphQLResponse
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return resp.StatusCode, err
	}

	if len(env.Errors) > 0 {
		first := env.Errors[0]
		code := first.Extensions.StatusCode
		if code == http.StatusNotFound {
			return code, metanfo.ErrNotFound
		}
		if code == http.StatusPreconditionFailed {
			return code, fmt.Errorf("sheyda: precondition failed")
		}
		msg := firstNonEmpty(first.Message, first.Extensions.Message, first.Extensions.Error)
		if msg == "" {
			msg = "graphql error"
		}
		return code, fmt.Errorf("sheyda: %s", msg)
	}

	if len(env.Data) == 0 || string(env.Data) == "null" {
		return resp.StatusCode, metanfo.ErrNotFound
	}

	if err := json.Unmarshal(env.Data, out); err != nil {
		return resp.StatusCode, err
	}

	return resp.StatusCode, nil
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

func extractGenres(tags []tagItem) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		name := strings.TrimSpace(t.Name)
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

func splitCast(groups []castGroup, roleByID, roleByName map[string]string) (directors []string, actors []metanfo.Actor) {
	for _, g := range groups {
		role := strings.ToUpper(strings.TrimSpace(g.Role))
		switch {
		case role == "DIRECTOR" || strings.Contains(g.Name, "کارگردان"):
			for _, a := range g.Artists {
				if name := strings.TrimSpace(a.FullName); name != "" {
					directors = append(directors, name)
				}
			}
		case role == "PERFORMER" || role == "ACTOR" || strings.Contains(g.Name, "بازیگر"):
			for _, a := range g.Artists {
				name := strings.TrimSpace(a.FullName)
				if name == "" {
					continue
				}
				charRole := roleByID[strings.TrimSpace(a.ID)]
				if charRole == "" {
					charRole = roleByName[name]
				}
				actors = append(actors, metanfo.Actor{
					Name:  name,
					Role:  charRole,
					Thumb: strings.TrimSpace(a.ImagePath),
				})
			}
		}
	}
	return directors, actors
}

type graphQLRequest struct {
	OperationName string         `json:"operationName,omitempty"`
	Variables     map[string]any `json:"variables,omitempty"`
	Query         string         `json:"query"`
}

type graphQLResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message    string `json:"message"`
		Extensions struct {
			Error      string `json:"error"`
			Message    string `json:"message"`
			StatusCode int    `json:"statusCode"`
		} `json:"extensions"`
	} `json:"errors"`
}

type statusField struct {
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
}

type getDidData struct {
	GetDid struct {
		StatusCode int    `json:"statusCode"`
		Message    string `json:"message"`
		Data       struct {
			DID string `json:"did"`
		} `json:"data"`
	} `json:"getDid"`
}

type tagItem struct {
	Name string `json:"name"`
}

type castGroup struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Artists []struct {
		ID        string `json:"id"`
		FullName  string `json:"fullName"`
		ImagePath string `json:"imagePath"`
	} `json:"artists"`
}

type statisticsDetails struct {
	TotalDislikePercentage float64 `json:"totalDislikePercentage"`
	TotalLikePercentage    float64 `json:"totalLikePercentage"`
	TotalLovePercentage    float64 `json:"totalLovePercentage"`
	TotalInterestCount     int     `json:"totalInterestCount"`
}

type programByUIDData struct {
	GetProgramByUid struct {
		Status statusField `json:"status"`
		Data   struct {
			Program struct {
				ID                  string             `json:"id"`
				UID                 string             `json:"uid"`
				Title               string             `json:"title"`
				TitleEnglish        string             `json:"titleEnglish"`
				Summary             string             `json:"summary"`
				Description         string             `json:"description"`
				ProductionYear      int                `json:"productionYear"`
				IsSolitary          bool               `json:"isSolitary"`
				PortraitImagePath   string             `json:"portraitImagePath"`
				LandscapeImagePath  string             `json:"landscapeImagePath"`
				BannerImagePath     string             `json:"bannerImagePath"`
				TypoGraphyImagePath string             `json:"typoGraphyImagePath"`
				StatisticsDetails   *statisticsDetails `json:"statisticsDetails"`
				Genres              []tagItem          `json:"genres"`
			} `json:"program"`
			Cast            []castGroup `json:"cast"`
			Genres          []tagItem   `json:"genres"`
			SolitaryEpisode *struct {
				Duration int `json:"duration"`
			} `json:"solitaryEpisode"`
		} `json:"data"`
	} `json:"getProgramByUid"`
}

type artistRolesData struct {
	GetProgramArtistRoles struct {
		Status statusField `json:"status"`
		Data   []struct {
			RollingAs string `json:"rollingAs"`
			Artist    struct {
				ID       string `json:"id"`
				FullName string `json:"fullName"`
			} `json:"artist"`
		} `json:"data"`
	} `json:"getProgramArtistRoles"`
}

type searchItem struct {
	UID               string `json:"uid"`
	Title             string `json:"title"`
	ProductionYear    int    `json:"productionYear"`
	IsSolitary        bool   `json:"isSolitary"`
	Type              string `json:"type"`
	PortraitImagePath string `json:"portraitImagePath"`
}

type searchData struct {
	Search struct {
		Status statusField `json:"status"`
		Data   struct {
			TitleMatch   []searchItem `json:"titleMatch"`
			ContextMatch []searchItem `json:"contextMatch"`
		} `json:"data"`
	} `json:"search"`
}
