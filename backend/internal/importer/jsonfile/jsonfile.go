// Package jsonfile is the "json" import source: it reads an importer.Bundle from a JSON file
// (the format written by `kanban export json`). This is also the path for scripts: convert
// anything (Trello, GitHub Issues, CSV …) into this format and import it (see docs/import.md).
package jsonfile

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"kanban/internal/importer"
	"os"
	"path/filepath"
)

func init() {
	importer.Register(importer.SourceFactory{
		Name:  "json",
		Usage: "Kanban JSON file (export of another instance or your own script)",
		Flags: func(fs *flag.FlagSet) func() (importer.Source, error) {
			file := fs.String("file", "", "JSON file in the Kanban import format (required)")
			return func() (importer.Source, error) {
				if *file == "" {
					return nil, errors.New("--file is required")
				}
				return &source{path: *file}, nil
			}
		},
	})
}

type source struct{ path string }

func (s *source) Fetch(_ context.Context, logf func(string, ...any)) (*importer.Bundle, error) {
	return ReadFile(s.path)
}

// ReadFile decodes a bundle and resolves attachment paths relative to the JSON file.
func ReadFile(path string) (*importer.Bundle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b importer.Bundle
	dec := json.NewDecoder(f)
	if err := dec.Decode(&b); err != nil {
		return nil, fmt.Errorf("%s: not a valid import file: %w", path, err)
	}
	if b.Source == "" {
		b.Source = "json"
	}
	base := filepath.Dir(path)
	for i := range b.Issues {
		for j := range b.Issues[i].Attachments {
			at := &b.Issues[i].Attachments[j]
			if at.Path != "" && !filepath.IsAbs(at.Path) {
				at.Path = filepath.Join(base, filepath.FromSlash(at.Path))
			}
		}
	}
	return &b, nil
}
