// Package prddoc reads a PRD document: a Product Requirements Document kept as
// a JSON file of sections and items, each a piece of Markdown with a stable
// id, named NN-name.prd.json.
//
// Load reads a document and validates it against the format's schema,
// prd.v1.json, which the package embeds; a file that is not JSON or does not
// validate is refused with a *LoadError that names every failing value by its
// JSON pointer. The types mirror the schema's members, and every one of them
// keeps its x- keys, an application's own data, through a load and a marshal.
//
// Render writes a document as a Markdown PRD: a comment line naming the
// document, the title, and one section per section of the document, each item
// in the form its kind takes in a PRD written by hand. Ids, suggested markers,
// refs and x- keys are not rendered, and the same document always gives the
// same bytes.
//
// Check reports a document's checklist: fourteen lines in a fixed order,
// three must lines (an intent, no open decision, ids that hold together) and
// eleven should lines about what a draft still lacks, and whether the
// document is ready, which is exactly when the must lines passed. It never
// refuses a document, writes nothing and fetches nothing.
//
// Import reads a Markdown PRD into a document: its # title, and a section
// for each ## heading, of the kind the heading names or custom. Lines in a
// fenced block are never read as a heading, a first line that is an HTML
// comment is skipped, so a render can be imported, and no text is lost. It
// reads no file and no clock, and refuses a file without exactly one title
// with an *ImportError that names the line.
//
// The package is what the specp command reads documents with.
package prddoc
