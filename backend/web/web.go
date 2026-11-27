// Package web embeds the built React frontend (copied into web/dist by `make web` / the Dockerfile).
package web

import "embed"

// Dist contains the frontend build under "dist/".
//
//go:embed all:dist
var Dist embed.FS
