package envelope

// What --render did with the render beside the document, the values of
// PRDResult.Rendered.
const (
	RenderedWritten   = "written"
	RenderedUnchanged = "unchanged"
)

// What --import did with the document beside the Markdown PRD, the value of
// PRDResult.Imported.
const ImportedWritten = "written"

// PRDResult is specp's result: the document that was read or imported, what
// was done with its render or with it, and the render itself, last, so a
// reader meets what it is before what it says.
type PRDResult struct {
	File       string `json:"file" description:"the document that was read, as the input named it; with --import, the document written beside the Markdown PRD, NN-name.prd.json"`
	ID         string `json:"id,omitempty" description:"the document's number, from its id; absent when it has none"`
	Name       string `json:"name,omitempty" description:"the document's name, from its name; absent when it has none"`
	Title      string `json:"title" description:"the document's title"`
	Status     string `json:"status,omitempty" description:"the document's status, draft or ready; absent when it has none"`
	Rendered   string `json:"rendered,omitempty" description:"with --render: written when the render beside the document was written, unchanged when it already held the same bytes; absent without --render"`
	RenderFile string `json:"render_file,omitempty" description:"with --render: the path of the render beside the document, NN-name.md"`
	DryRun     bool   `json:"dry_run,omitempty" description:"true when --dry-run wrote nothing: rendered or imported then says what the call without it would have done"`
	Ready      *bool  `json:"ready,omitempty" description:"with --check: true exactly when the three must lines of the checklist passed, so the document can be handed to the spec step; absent without --check"`
	// Checklist is nil without --check, which is what leaves it out.
	Checklist []PRDCheckLine `json:"checklist,omitempty" description:"with --check: the fourteen lines of the checklist in their fixed order, intent, no_open_decisions, ids_resolve, goals, non_goals, background, requirement_area, flow, size, split_covers, refs_exist, packages_in_manifest, nothing_suggested, render_current; absent without --check"`
	Markdown  string         `json:"markdown,omitempty" description:"the render of the document as a Markdown PRD; absent with --render, which writes it beside the document instead, and with --check"`
	Imported  string         `json:"imported,omitempty" description:"with --import: written when the document was written beside the Markdown PRD, or with --dry-run would have been; absent without --import"`
	// Document is the imported document as JSON, set by the command; a
	// decoder reads it as any JSON value, since this package cannot name the
	// document's type.
	Document any `json:"document,omitempty" description:"with --import --dry-run: the document as the call without --dry-run would write it; absent otherwise"`
}

// PRDCheckLine is one line of the checklist of a document.
type PRDCheckLine struct {
	Level  string   `json:"level" description:"must, a condition for handing the document to the spec step, or should"`
	ID     string   `json:"id" description:"what the line checks: intent, no_open_decisions, ids_resolve, goals, non_goals, background, requirement_area, flow, size, split_covers, refs_exist, packages_in_manifest, nothing_suggested or render_current"`
	Passed bool     `json:"passed" description:"whether the document meets the line"`
	About  []string `json:"about,omitempty" description:"when the line did not pass: the item ids, section ids, targets or paths it is about, each once; absent when it passed"`
	Note   string   `json:"note,omitempty" description:"why a line that does not apply to the document passed, such as flow under profile lite; absent otherwise"`
}

// PRDEnvelope is what the specp command writes.
type PRDEnvelope = Envelope[*PRDResult]

// DecodeSpecp reads the envelope the specp command wrote.
func DecodeSpecp(data []byte) (PRDEnvelope, error) { return Decode[*PRDResult](data) }
