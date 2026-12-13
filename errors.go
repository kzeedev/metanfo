package metanfo

import "errors"

// Sentinel errors returned by Client and Provider implementations.
var (
	// ErrNoProviders is returned when a Client operation is called with no providers registered.
	ErrNoProviders = errors.New("metanfo: no providers registered")
	// ErrProviderNotFound is returned when a requested provider name is not registered on the Client.
	ErrProviderNotFound = errors.New("metanfo: provider not found")
	// ErrUnsupportedID is returned when no provider recognizes or can parse the given media ID or URL.
	ErrUnsupportedID = errors.New("metanfo: no provider can handle ID")
	// ErrNotFound is returned when the requested media item does not exist on the upstream provider.
	ErrNotFound = errors.New("metanfo: media not found")
	// ErrUnsupportedMediaType is returned when an operation receives an unrecognized MediaType.
	ErrUnsupportedMediaType = errors.New("metanfo: unsupported media type")
)
