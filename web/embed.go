package web

import "embed"

// Assets contains the production frontend. Vite writes into dist.
//
//go:embed all:dist
var Assets embed.FS
