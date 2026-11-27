// Command kanban is the Kanban server and command line tool.
//
//	kanban [serve]            start the HTTP server (default)
//	kanban import <source>    import a project (jira, openproject, json)
//	kanban export json        export a project
package main

import (
	"os"

	"kanban/internal/app"
)

func main() {
	os.Exit(app.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
