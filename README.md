<p align="center">
  <img src="assets/logo.png" alt="metanfo logo" width="260" />
</p>

[![Go Reference](https://pkg.go.dev/badge/github.com/kzeedev/metanfo.svg)](https://pkg.go.dev/github.com/kzeedev/metanfo)
[![CI](https://github.com/kzeedev/metanfo/actions/workflows/ci.yml/badge.svg)](https://github.com/kzeedev/metanfo/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/kzeedev/metanfo?style=flat)](https://github.com/kzeedev/metanfo/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/kzeedev/metanfo?style=flat)](https://go.dev/)
[![License](https://img.shields.io/github/license/kzeedev/metanfo?style=flat)](https://github.com/kzeedev/metanfo/blob/main/LICENSE)

# metanfo

`metanfo` is a Go library and CLI tool that fetches movie, TV show, and anime metadata from international and Iranian streaming providers, downloads local artworks and cast photos, and generates Kodi/Jellyfin/Emby-compatible `.nfo` files.

## Features

- **Unified metadata model** across 9 providers (TMDB, IMDb, AniList, Filimo, Namava, FilmNet, Sheyda, Tamashakhoneh, Telewebion).
- **Kodi / Jellyfin / Emby NFO generation** (`movie.nfo` and `tvshow.nfo`) with ratings, unique IDs, genres, countries, directors, cast/crew, and local artwork references.
- **Automatic artwork & cast photo downloading** (`poster`, `fanart`, `clearlogo`, `banner`, and `.actors/` portraits) with local relative paths embedded directly in the generated NFO.
- **Concurrent multi-provider search** and automatic provider routing from IDs or URLs.
- **Proxy and timeout support** (HTTP / SOCKS5).

## Supported Providers

| Provider | Name | Accepted IDs & URLs | Fetch | Search |
| --- | --- | --- | --- | --- |
| **TMDB** | `tmdb` | `tmdb:<id>`, `tmdb:movie:<id>`, `tmdb:tv:<id>`, `themoviedb.org/(movie\|tv)/<id>`, `tt<digits>`, `imdb.com/title/tt<digits>` | Yes (requires `TMDB_API_KEY`) | Yes (requires `TMDB_API_KEY`) |
| **IMDb** | `imdb` | `tt<digits>`, `imdb.com/title/tt<digits>` | Disabled | Yes |
| **AniList** | `anilist` | `anilist:<id>`, `al:<id>`, `anilist.co/anime/<id>` | Yes | Yes |
| **Filimo** | `filimo` | `filimo:<uid>`, `filimo.com/(m\|n)/<uid>` | Yes | Yes |
| **Namava** | `namava` | `namava:<id>`, `namava.ir/(movie\|series)/<id>` | Yes | Yes |
| **FilmNet** | `filmnet` | `filmnet:<id>`, `filmnet.ir/contents/<id>` | Yes | Yes |
| **Sheyda** | `sheyda` | `sheyda:<uid>`, `sheyda.tv/p/<uid>` | Yes | Yes |
| **Tamashakhoneh** | `tamashakhoneh` | `tamashakhoneh:<id>`, `tmk:<id>`, `tmk.ir/(movies\|series)/<id>`, `tamashakhoneh.ir/(movies\|series)/<id>` | Yes | Yes |
| **Telewebion** | `telewebion` | `telewebion:0x<hex>`, `0x<hex>`, `telewebion.(ir\|com)/.../0x<hex>` | Yes | Disabled |

## Installation

### Prebuilt Binaries

Download the latest binary for Linux, macOS, or Windows from the [GitHub Releases](https://github.com/kzeedev/metanfo/releases) page.

### Install with Go

```bash
go install github.com/kzeedev/metanfo/cmd/metanfo@latest
```

## CLI Usage

```text
metanfo search [flags] <query>
metanfo fetch  [flags] <id-or-url>
```

### Common Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-provider` | `""` | Target a specific provider (`tmdb`, `imdb`, `anilist`, `filimo`, `namava`, `filmnet`, `sheyda`, `telewebion`, `tamashakhoneh`) |
| `-type` | `""` | Media type filter (`movie`, `tvshow`) |
| `-tmdb-key` | `$TMDB_API_KEY` | TMDB v3 API key or v4 Bearer token |
| `-lang` | `fa-IR` | Primary language for TMDB |
| `-fallback-lang` | `en-US` | Fallback language for TMDB when title/plot is empty |
| `-proxy` | `""` | HTTP or SOCKS5 proxy URL |
| `-timeout` | `20s` | HTTP request timeout |

### Fetch Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-out` | `.` | Output directory for NFO, artworks, and `.actors/` |
| `-nfo` | `""` | Custom NFO filename (defaults to `movie.nfo`, `<prefix>.nfo`, or `tvshow.nfo`) |
| `-prefix` | `""` | Filename prefix for artworks (e.g. `Inception (2010)`) |
| `-no-nfo` | `false` | Skip generating the NFO file |

### Examples

```bash
# Search across all enabled providers
metanfo search "Inception"

# Search on a specific provider
metanfo search -provider sheyda "تاکسی"
metanfo search -provider anilist -type movie "Attack On Titan"

# Fetch metadata, download artworks & cast photos, and write movie.nfo / tvshow.nfo
metanfo fetch -out "./Inception (2010)" "tmdb:movie:27205"
metanfo fetch -out "./Taxi" "https://www.sheyda.tv/p/368768fd60d"
metanfo fetch -out "./Attack On Titan" "anilist:16498"
metanfo fetch -out "./Movie" "https://tmk.ir/movies/10042139"
```

### Output Structure

```text
./Inception (2010)/
├── movie.nfo
├── poster.jpg
├── fanart.jpg
├── clearlogo.png
└── .actors/
    ├── Leonardo_DiCaprio.jpg
    └── ...
```

## Library Usage

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/kzeedev/metanfo"
	"github.com/kzeedev/metanfo/artwork"
	"github.com/kzeedev/metanfo/nfo"
	"github.com/kzeedev/metanfo/provider/anilist"
	"github.com/kzeedev/metanfo/provider/sheyda"
	"github.com/kzeedev/metanfo/provider/tamashakhoneh"
)

func main() {
	client := metanfo.New(
		metanfo.WithProvider(
			anilist.New(),
			sheyda.New(),
			tamashakhoneh.New(), // defaults to tmk.ir; use tamashakhoneh.WithDomain(tamashakhoneh.DomainTamashakhoneh) if needed
		),
	)

	ctx := context.Background()
	media, err := client.Fetch(ctx, "anilist:16498", metanfo.MediaTypeAny)
	if err != nil {
		log.Fatal(err)
	}

	dl := artwork.New()
	res, _ := dl.Download(ctx, "./out", media)
	fmt.Println("Poster saved to:", res.Poster)

	if err := nfo.WriteFile("./out/movie.nfo", media); err != nil {
		log.Fatal(err)
	}
}
```

## Development

```bash
go vet ./...
go test -v ./...
go build ./...
```

## License

Licensed under the [Apache License 2.0](LICENSE).
