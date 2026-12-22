// Package schemas holds the published JSON Schemas of the documents the tools
// and the skills exchange: the files docs/controller.md and the format
// publish, embedded, so that a program validates against the same copy a
// person reads.
package schemas

import "embed"

// FS holds every published schema, each under its file name, such as
// af-impl-result.v1.json.
//
//go:embed *.json
var FS embed.FS

// ImplResult is the file name of the schema of the result an af-impl run in
// a controller's mode (--no-merge, --rework, --review) writes.
const ImplResult = "af-impl-result.v1.json"

// ImplFindings is the file name of the schema of the findings an af-impl
// review writes and an af-impl rework takes.
const ImplFindings = "af-impl-findings.v1.json"
