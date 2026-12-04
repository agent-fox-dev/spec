package envelope

// What --render did with the render beside the document, the values of
// PRDResult.Rendered.
const (
	RenderedWritten   = "written"
	RenderedUnchanged = "unchanged"
)

// PRDResult is specp's result: the document that was read, what was done with
// its render, and the render itself, last, so a reader meets what it is before
// what it says.
type PRDResult struct {
	File       string `json:"file" description:"the document that was read, as the input named it"`
	ID         string `json:"id,omitempty" description:"the document's number, from its id; absent when it has none"`
	Name       string `json:"name,omitempty" description:"the document's name, from its name; absent when it has none"`
	Title      string `json:"title" description:"the document's title"`
	Status     string `json:"status,omitempty" description:"the document's status, draft or ready; absent when it has none"`
	Rendered   string `json:"rendered,omitempty" description:"with --render: written when the render beside the document was written, unchanged when it already held the same bytes; absent without --render"`
	RenderFile string `json:"render_file,omitempty" description:"with --render: the path of the render beside the document, NN-name.md"`
	DryRun     bool   `json:"dry_run,omitempty" description:"true when --dry-run left the render beside the document as it was; rendered then says what --render would have done"`
	Markdown   string `json:"markdown,omitempty" description:"the render of the document as a Markdown PRD; absent with --render, which writes it beside the document instead"`
}

// PRDEnvelope is what the specp command writes.
type PRDEnvelope = Envelope[*PRDResult]

// DecodeSpecp reads the envelope the specp command wrote.
func DecodeSpecp(data []byte) (PRDEnvelope, error) { return Decode[*PRDResult](data) }
