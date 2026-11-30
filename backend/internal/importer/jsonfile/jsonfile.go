// Package jsonfile is the "json" import source: it reads an importer.Bundle from a JSON file
// (the format written by `kanban export json`). This is also the path for scripts: convert
// anything (Trello, GitHub Issues, CSV …) into this format and import it (see docs/import.md).
//
// Attachment files are referenced by paths relative to the JSON file. They are opened through
// an os.Root anchored at the JSON file's directory, so a bundle can never read files outside
// that directory — neither via "../", absolute paths nor symlinks.
package jsonfile

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"kanban/internal/importer"
	"os"
	"path/filepath"
	"strings"
)

// MaxFileBytes limits the size of the JSON document itself (attachments are separate files).
const MaxFileBytes = 512 << 20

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

func (s *source) Fetch(_ context.Context, _ func(string, ...any)) (*importer.Bundle, error) {
	return ReadFile(s.path)
}

// ReadFile decodes and validates a bundle. Attachment paths are resolved relative to the JSON
// file; each attachment gets a Fetch function that opens the file inside that directory only.
// Attachments whose path is absolute or escapes the directory are dropped with a warning.
func ReadFile(path string) (*importer.Bundle, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	resolveAttachments(b, dir)
	return b, nil
}

// Decode reads a bundle from r (at most MaxFileBytes) and checks its basic structure.
func Decode(r io.Reader) (*importer.Bundle, error) {
	lr := &io.LimitedReader{R: r, N: MaxFileBytes + 1}
	var b importer.Bundle
	if err := json.NewDecoder(lr).Decode(&b); err != nil {
		if lr.N <= 0 {
			return nil, fmt.Errorf("import file exceeds %d MB", MaxFileBytes>>20)
		}
		return nil, fmt.Errorf("not a valid import file: %w", err)
	}
	if b.Source == "" {
		b.Source = "json"
	}
	if err := validate(&b); err != nil {
		return nil, err
	}
	return &b, nil
}

// validate rejects bundles without usable issue identities (every issue needs a unique
// external id). Dangling parent or link references are only warned about: the writer skips them.
func validate(b *importer.Bundle) error {
	ids := make(map[string]bool, len(b.Issues))
	for i, is := range b.Issues {
		if strings.TrimSpace(is.ExternalID) == "" {
			return fmt.Errorf("issue #%d has no external_id", i+1)
		}
		if ids[is.ExternalID] {
			return fmt.Errorf("duplicate issue external_id %q", is.ExternalID)
		}
		ids[is.ExternalID] = true
	}
	for _, is := range b.Issues {
		if is.ParentID != "" && !ids[is.ParentID] {
			b.Warnings = append(b.Warnings, fmt.Sprintf("issue %s references unknown parent %s", is.ExternalID, is.ParentID))
		}
		if is.EpicID != "" && !ids[is.EpicID] {
			b.Warnings = append(b.Warnings, fmt.Sprintf("issue %s references unknown epic %s", is.ExternalID, is.EpicID))
		}
	}
	for _, l := range b.Links {
		if !ids[l.SourceID] || !ids[l.TargetID] {
			b.Warnings = append(b.Warnings, fmt.Sprintf("link %s → %s references an unknown issue", l.SourceID, l.TargetID))
		}
	}
	return nil
}

// resolveAttachments makes attachment paths absolute (for display) and attaches a Fetch that
// opens the file through an os.Root anchored at dir.
func resolveAttachments(b *importer.Bundle, dir string) {
	for i := range b.Issues {
		kept := b.Issues[i].Attachments[:0]
		for _, at := range b.Issues[i].Attachments {
			if at.Path == "" {
				kept = append(kept, at)
				continue
			}
			rel := filepath.FromSlash(at.Path)
			if !filepath.IsLocal(rel) {
				b.Warnings = append(b.Warnings, fmt.Sprintf("attachment %q of issue %s skipped: path %q is outside the import directory",
					at.Filename, b.Issues[i].ExternalID, at.Path))
				continue
			}
			at.Path = filepath.Join(dir, rel)
			at.Fetch = openInRoot(dir, rel)
			kept = append(kept, at)
		}
		b.Issues[i].Attachments = kept
	}
}

// openInRoot opens name relative to dir without following symlinks out of dir.
func openInRoot(dir, name string) func(context.Context) (io.ReadCloser, error) {
	return func(context.Context) (io.ReadCloser, error) {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		f, err := root.Open(name)
		root.Close()
		if err != nil {
			return nil, err
		}
		return f, nil
	}
}
