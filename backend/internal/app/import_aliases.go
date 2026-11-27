package app

import "kanban/internal/importer"

// Aliases for the importer model used by the writer (see internal/importer).
type (
	ImportBundle     = importer.Bundle
	ImportProject    = importer.Project
	ImportUser       = importer.User
	ImportStatus     = importer.Status
	ImportSprint     = importer.Sprint
	ImportVersion    = importer.Version
	ImportIssue      = importer.Issue
	ImportComment    = importer.Comment
	ImportAttachment = importer.Attachment
	ImportLink       = importer.Link
)

// mustSource returns a registered source factory (names come from importer.SourceNames).
func mustSource(name string) importer.SourceFactory {
	f, _ := importer.Lookup(name)
	return f
}
