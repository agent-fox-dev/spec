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
// The package is what the specp command reads documents with.
package prddoc
