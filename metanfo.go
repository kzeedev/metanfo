// Package metanfo provides a unified client and data model for fetching movie
// and TV show metadata from multiple international and Iranian streaming providers.
package metanfo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Option configures a Client created by New.
type Option func(*Client)

// Client coordinates metadata lookups and searches across one or more registered Providers.
type Client struct {
	httpClient *http.Client
	providers  []Provider
}

// New creates a Client with sensible defaults and applies any provided Options.
func New(opts ...Option) *Client {
	c := &Client{
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// WithHTTPClient sets the default HTTP client used by the Client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithProvider registers one or more non-nil metadata Providers on the Client.
func WithProvider(providers ...Provider) Option {
	return func(c *Client) {
		for _, p := range providers {
			if p != nil {
				c.providers = append(c.providers, p)
			}
		}
	}
}

// Providers returns the names of all registered providers in registration order.
func (c *Client) Providers() []string {
	names := make([]string, 0, len(c.providers))
	for _, p := range c.providers {
		names = append(names, p.Name())
	}
	return names
}

// Fetch resolves metadata for id by routing to the first registered provider whose CanHandleID returns true.
func (c *Client) Fetch(ctx context.Context, id string, mediaType MediaType) (*Media, error) {
	if len(c.providers) == 0 {
		return nil, ErrNoProviders
	}

	id = strings.TrimSpace(id)
	for _, p := range c.providers {
		if p.CanHandleID(id) {
			return p.Fetch(ctx, id, mediaType)
		}
	}

	return nil, ErrUnsupportedID
}

// FetchFrom fetches metadata for id from the specifically named provider.
func (c *Client) FetchFrom(ctx context.Context, providerName, id string, mediaType MediaType) (*Media, error) {
	p, err := c.findProvider(providerName)
	if err != nil {
		return nil, ErrProviderNotFound
	}
	return p.Fetch(ctx, id, mediaType)
}

// Search queries all registered providers concurrently and aggregates their results.
// It returns an error only if every registered provider fails and no results are collected.
func (c *Client) Search(ctx context.Context, query string, mediaType MediaType) ([]SearchResult, error) {
	if len(c.providers) == 0 {
		return nil, ErrNoProviders
	}

	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results []SearchResult
		errs    []error
	)

	for _, p := range c.providers {
		wg.Add(1)
		go func(prov Provider) {
			defer wg.Done()

			res, err := prov.Search(ctx, query, mediaType)
			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				errs = append(errs, err)
				return
			} else {
				results = append(results, res...)
			}
		}(p)
	}

	wg.Wait()

	if len(results) == 0 && len(errs) == len(c.providers) {
		return nil, errors.Join(errs...)
	}

	return results, nil
}

// SearchFrom searches for query using only the specifically named provider.
func (c *Client) SearchFrom(ctx context.Context, providerName, query string, mediaType MediaType) ([]SearchResult, error) {
	p, err := c.findProvider(providerName)
	if err != nil {
		return nil, err
	}

	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	return p.Search(ctx, query, mediaType)
}

func (c *Client) findProvider(name string) (Provider, error) {
	if len(c.providers) == 0 {
		return nil, ErrNoProviders
	}

	for _, p := range c.providers {
		if strings.EqualFold(p.Name(), name) {
			return p, nil
		}
	}
	return nil, ErrProviderNotFound
}
