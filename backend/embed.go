package main

import "embed"

// The React build is copied into web/dist before `go build` (see Dockerfile / Makefile).
//
//go:embed all:web/dist
var webFS embed.FS
