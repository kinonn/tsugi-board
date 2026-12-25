// Package docs embeds API documentation served by the HTTP layer.
package docs

import _ "embed"

// OpenAPI is the embedded OpenAPI 3 specification served at /api-docs.
//
//go:embed openapi.yaml
var OpenAPI []byte
