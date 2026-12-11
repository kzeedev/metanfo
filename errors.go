package metanfo

import "errors"

var (
	ErrNoProviders          = errors.New("metanfo: no providers registered")
	ErrProviderNotFound     = errors.New("metanfo: provider not found")
	ErrUnsupportedID        = errors.New("metanfo: no provider can handle ID")
	ErrNotFound             = errors.New("metanfo: media not found")
	ErrUnsupportedMediaType = errors.New("metanfo: unsupported media type")
)
