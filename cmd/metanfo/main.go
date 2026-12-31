// Command metanfo searches for movies and TV shows, downloads their artworks,
// and generates Kodi/Jellyfin-compatible NFO files.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/joho/godotenv"
	"github.com/kzeedev/metanfo"
	"github.com/kzeedev/metanfo/artwork"
	"github.com/kzeedev/metanfo/nfo"
	"github.com/kzeedev/metanfo/provider/anilist"
	"github.com/kzeedev/metanfo/provider/filimo"
	"github.com/kzeedev/metanfo/provider/filmnet"
	"github.com/kzeedev/metanfo/provider/imdb"
	"github.com/kzeedev/metanfo/provider/namava"
	"github.com/kzeedev/metanfo/provider/sheyda"
	"github.com/kzeedev/metanfo/provider/tamashakhoneh"
	"github.com/kzeedev/metanfo/provider/telewebion"
	"github.com/kzeedev/metanfo/provider/tmdb"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

// commonConfig holds CLI flags shared between the search and fetch subcommands.
type commonConfig struct {
	tmdbKey      string
	lang         string
	fallbackLang string
	provider     string
	mediaType    string
	proxyURL     string
	timeout      time.Duration
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	if err := godotenv.Load(); err != nil {
		fmt.Fprintln(os.Stderr, "warning: no .env file found")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "search":
		err = runSearch(ctx, os.Args[2:])
	case "fetch":
		err = runFetch(ctx, os.Args[2:])
	case "version", "-v", "--version":
		fmt.Printf("metanfo %s\n", version)
		return
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `metanfo - Fetch movie/TV metadata, generate NFO files, and download artworks.

Usage:
  metanfo search  [flags] <query>
  metanfo fetch   [flags] <id-or-url>
  metanfo version

Examples:
  metanfo search -lang fa-IR "Inception"
  metanfo fetch -out ./Inception "tmdb:27205"
  metanfo fetch -provider filimo -out ./movie "https://www.filimo.com/n/abcde"`)
}

func bindCommonFlags(fs *flag.FlagSet, cfg *commonConfig) {
	fs.StringVar(&cfg.tmdbKey, "tmdb-key", os.Getenv("TMDB_API_KEY"), "TMDB API key or v4 Bearer token (env: TMDB_API_KEY)")
	fs.StringVar(&cfg.lang, "lang", "fa-IR", "primary language for TMDB")
	fs.StringVar(&cfg.fallbackLang, "fallback-lang", "en-US", "fallback language when primary fields are empty")
	fs.StringVar(&cfg.provider, "provider", "", "target a specific provider (tmdb, imdb, anilist, filimo, namava, filmnet, sheyda, telewebion, tamashakhoneh)")
	fs.StringVar(&cfg.mediaType, "type", "", "media type filter (movie, tvshow)")
	fs.StringVar(&cfg.proxyURL, "proxy", "", "HTTP/SOCKS5 proxy URL")
	fs.DurationVar(&cfg.timeout, "timeout", 20*time.Second, "HTTP request timeout")
}

// buildClient constructs a metanfo.Client with all configured providers and a shared HTTP client.
func buildClient(cfg commonConfig) (*metanfo.Client, *http.Client, error) {
	hc, err := buildHTTPClient(cfg.proxyURL, cfg.timeout)
	if err != nil {
		return nil, nil, err
	}

	var providers []metanfo.Provider

	providers = append(providers,
		imdb.New(imdb.WithHTTPClient(hc)),
		anilist.New(anilist.WithHTTPClient(hc)),
		filimo.New(filimo.WithHTTPClient(hc)),
		namava.New(namava.WithHTTPClient(hc)),
		filmnet.New(filmnet.WithHTTPClient(hc)),
		sheyda.New(sheyda.WithHTTPClient(hc)),
		telewebion.New(telewebion.WithHTTPClient(hc)),
		tamashakhoneh.New(tamashakhoneh.WithHTTPClient(hc)),
	)

	if strings.TrimSpace(cfg.tmdbKey) != "" {
		tp, err := tmdb.New(
			cfg.tmdbKey,
			tmdb.WithLanguage(cfg.lang),
			tmdb.WithFallbackLanguage(cfg.fallbackLang),
			tmdb.WithHTTPClient(hc),
		)
		if err != nil {
			return nil, nil, err
		}
		providers = append(providers, tp)
	}

	client := metanfo.New(
		metanfo.WithHTTPClient(hc),
		metanfo.WithProvider(providers...),
	)
	return client, hc, nil
}

func buildHTTPClient(proxyRaw string, timeout time.Duration) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if strings.TrimSpace(proxyRaw) != "" {
		u, err := url.Parse(strings.TrimSpace(proxyRaw))
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL: %w", err)
		}
		transport.Proxy = http.ProxyURL(u)
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}, nil
}

func parseMediaType(raw string) (metanfo.MediaType, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "movie":
		return metanfo.MediaTypeMovie, nil
	case "tv", "tvshow", "series":
		return metanfo.MediaTypeTVShow, nil
	default:
		return "", fmt.Errorf("invalid media type %q (expected movie or tvshow)", raw)
	}
}

func runSearch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	var cfg commonConfig
	bindCommonFlags(fs, &cfg)

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("search query is required")
	}

	mType, err := parseMediaType(cfg.mediaType)
	if err != nil {
		return err
	}
	client, _, err := buildClient(cfg)
	if err != nil {
		return err
	}

	query := strings.Join(fs.Args(), " ")

	var results []metanfo.SearchResult
	if cfg.provider != "" {
		results, err = client.SearchFrom(ctx, cfg.provider, query, mType)
	} else {
		results, err = client.Search(ctx, query, mType)
	}
	if err != nil {
		return err
	}

	if len(results) == 0 {
		fmt.Println("No results found.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PROVIDER\tID\tTYPE\tYEAR\tTITLE")
	for _, r := range results {
		year := "-"
		if r.Year > 0 {
			year = fmt.Sprintf("%d", r.Year)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.Provider, r.ID, r.MediaType, year, r.Title)
	}
	return w.Flush()
}

func runFetch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	var (
		cfg     commonConfig
		outDir  string
		nfoName string
		prefix  string
		noNFO   bool
	)

	bindCommonFlags(fs, &cfg)
	fs.StringVar(&outDir, "out", ".", "output directory for NFO and artworks")
	fs.StringVar(&nfoName, "nfo", "", "custom NFO filename (default: movie.nfo or tvshow.nfo)")
	fs.StringVar(&prefix, "prefix", "", "filename prefix for artworks (e.g. 'Inception (2010)')")
	fs.BoolVar(&noNFO, "no-nfo", false, "skip generating the NFO file")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("media ID or URL is required")
	}

	mType, err := parseMediaType(cfg.mediaType)
	if err != nil {
		return err
	}

	client, hc, err := buildClient(cfg)
	if err != nil {
		return err
	}

	target := fs.Arg(0)

	var media *metanfo.Media
	if cfg.provider != "" {
		media, err = client.FetchFrom(ctx, cfg.provider, target, mType)
	} else {
		media, err = client.Fetch(ctx, target, mType)
	}
	if err != nil {
		return err
	}

	fmt.Printf("Title: %s (%d) [%s]\n", media.Title, media.Year, media.Type)

	dl := artwork.New(artwork.WithHTTPClient(hc))
	res, dlErr := dl.DownloadPrefixed(ctx, outDir, prefix, media)
	if res != nil {
		printSavedArtwork("Poster", res.Poster)
		printSavedArtwork("Fanart", res.Fanart)
		printSavedArtwork("ClearLogo", res.ClearLogo)
		printSavedArtwork("Banner", res.Banner)

		savedCast := 0
		for _, p := range res.Cast {
			if p != "" {
				savedCast++
			}
		}
		if savedCast > 0 {
			fmt.Printf("Saved %d crew photos: %s\n", savedCast, filepath.Join(outDir, ".actors"))
		}
	}
	if dlErr != nil {
		fmt.Fprintf(os.Stderr, "warning: some artworks failed to download: %v\n", dlErr)
	}

	if !noNFO {
		fileName := nfoName
		if fileName == "" {
			if media.Type == metanfo.MediaTypeTVShow {
				fileName = "tvshow.nfo"
			} else if prefix != "" {
				fileName = prefix + ".nfo"
			} else {
				fileName = "movie.nfo"
			}
		}
		nfoPath := fileName
		if !filepath.IsAbs(nfoPath) {
			nfoPath = filepath.Join(outDir, fileName)
		}
		applyLocalMediaPaths(filepath.Dir(nfoPath), media, res)
		if err := nfo.WriteFile(nfoPath, media); err != nil {
			return fmt.Errorf("write nfo: %w", err)
		}
		fmt.Printf("Saved NFO: %s\n", nfoPath)
	}

	return nil
}

// applyLocalMediaPaths replaces media artwork and cast thumb URLs with local paths relative to nfoDir.
func applyLocalMediaPaths(nfoDir string, media *metanfo.Media, res *artwork.Result) {
	if res == nil {
		media.Artworks = metanfo.Artworks{}
		for i := range media.Cast {
			media.Cast[i].Thumb = ""
		}
		return
	}

	media.Artworks = metanfo.Artworks{
		Poster:    localArtworkPath(nfoDir, res.Poster),
		Fanart:    localArtworkPath(nfoDir, res.Fanart),
		ClearLogo: localArtworkPath(nfoDir, res.ClearLogo),
		Banner:    localArtworkPath(nfoDir, res.Banner),
	}
	for i := range media.Cast {
		if i < len(res.Cast) {
			media.Cast[i].Thumb = localArtworkPath(nfoDir, res.Cast[i])
		} else {
			media.Cast[i].Thumb = ""
		}
	}
}

func localArtworkPath(nfoDir, savedPath string) string {
	if savedPath == "" {
		return ""
	}
	if rel, err := filepath.Rel(nfoDir, savedPath); err == nil {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(savedPath)
}

func printSavedArtwork(label, path string) {
	if path != "" {
		fmt.Printf("Saved %s: %s\n", label, path)
	}
}
