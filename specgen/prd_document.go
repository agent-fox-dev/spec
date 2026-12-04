package specgen

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/agent-fox-dev/agentkit-go/core"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
)

// documentNotReady refuses a PRD document whose must lines do not all pass:
// an open question handed to an unattended run is a question a model
// answers, and refusing it before the first model call costs nothing. The
// message lists each failing line with what it is about and names the specp
// call that shows the whole checklist. An input that is no document, or a
// run without a workspace to resolve the document against, is nil here.
func documentNotReady(o Options) *Failure {
	doc := o.Input.Document
	if doc == nil || o.Workspace == nil {
		return nil
	}
	root := o.Workspace.Root()
	list := prddoc.Check(doc, prddoc.CheckOptions{
		File:     o.Input.Origin,
		Root:     root,
		SpecsDir: afspec.ResolveSpecsDir(o.SpecsDir, root),
	})
	if list.Ready {
		return nil
	}
	var failing []string
	for _, l := range list.Lines {
		if l.Level == prddoc.LevelMust && !l.Passed {
			failing = append(failing, l.ID+": "+strings.Join(l.About, ", "))
		}
	}
	return failf("input", "input", "the PRD document %s is not ready to be specified: %s; run specp %s --check for its checklist",
		o.Input.Origin, strings.Join(failing, "; "), o.Input.Origin)
}

// documentInput is what a PRD document says that the phases would otherwise
// have to find again in its render, or could get wrong: the intent every PRD
// of the run keeps, the files to read first, the packages the work builds
// on, the profile, and the decisions the PRD phase may revisit. It is read
// once, before the first phase; a run on any other input has none, and every
// method of a nil one leaves the run as it would be without a document.
type documentInput struct {
	// intent is the text of the document's intent section, which every PRD
	// the run submits keeps verbatim.
	intent string
	// files are the document's file refs that name a regular file of the
	// repository, once each, in document order.
	files []RelevantFile
	// packages are the directory names of the packages its spec refs name,
	// once each, in document order.
	packages []string
	// profile is the document's profile as a package records it
	// (normalizeProfile), and hasProfile whether the document names one.
	profile    string
	hasProfile bool
	// decisions is the block naming its provisional decisions, or "".
	decisions string
}

// readDocument is what the run's PRD document says, or nil when the input is
// no document. A file ref that names no regular file of the repository and a
// spec ref that names no package of the spec root or its archive are left
// out, each named in a warning: a relevant file must be one a phase can read,
// and a dependency on no package makes the package invalid.
func readDocument(o Options, specsDir string) *documentInput {
	doc := o.Input.Document
	if doc == nil {
		return nil
	}
	d := &documentInput{intent: documentIntent(doc), decisions: provisionalDecisionsBlock(doc)}
	if doc.Profile != "" {
		d.profile, d.hasProfile = normalizeProfile(doc.Profile), true
	}
	var missing, unknown []string
	for _, r := range documentRefs(doc) {
		switch r.To {
		case "file":
			target := path.Clean(r.Target)
			if slices.ContainsFunc(d.files, func(f RelevantFile) bool { return f.Path == target }) || slices.Contains(missing, target) {
				continue
			}
			if o.Workspace == nil || len(validateRelevantFiles(o.Workspace, []RelevantFile{{Path: target}})) > 0 {
				missing = append(missing, target)
				continue
			}
			why := strings.TrimSpace(r.Note)
			if why == "" {
				why = "the PRD document points at it"
			}
			d.files = append(d.files, RelevantFile{Path: target, Why: why})
		case "spec":
			dir, ok := prddoc.FindPackage(specsDir, r.Target)
			switch {
			case !ok && !slices.Contains(unknown, r.Target):
				unknown = append(unknown, r.Target)
			case ok && !slices.Contains(d.packages, dir):
				d.packages = append(d.packages, dir)
			}
		}
	}
	if len(missing) > 0 {
		o.Run.Warn(cli.WarnRelevantFilesUnavailable, "low", "the PRD document %s points at files that are not regular files "+
			"of the repository, so they are not among the relevant files: %s", o.Input.Origin, strings.Join(missing, ", "))
	}
	if len(unknown) > 0 {
		o.Run.Warn(cli.WarnPRDSpecRefUnknown, "low", "the PRD document %s points at specs that name no package of %s or its "+
			"archive, so the package does not depend on them: %s", o.Input.Origin, specsDir, strings.Join(unknown, ", "))
	}
	return d
}

// documentIntent is the text of doc's intent section, "" when it has none.
func documentIntent(doc *prddoc.Document) string {
	for _, s := range doc.Sections {
		if s.Kind == "intent" {
			return s.Text
		}
	}
	return ""
}

// documentRefs are the refs of every item of doc and of the items under it,
// in document order.
func documentRefs(doc *prddoc.Document) []prddoc.Ref {
	var refs []prddoc.Ref
	var walk func([]prddoc.Item)
	walk = func(items []prddoc.Item) {
		for _, it := range items {
			refs = append(refs, it.Refs...)
			walk(it.Items)
		}
	}
	for _, s := range doc.Sections {
		walk(s.Items)
	}
	return refs
}

// dependencies are the numbers of the packages the document points at, which
// the package's tasks must depend on.
func (d *documentInput) dependencies() []string {
	if d == nil {
		return nil
	}
	var out []string
	for _, dir := range d.packages {
		number, _, _ := strings.Cut(dir, "_")
		if !slices.Contains(out, number) {
			out = append(out, number)
		}
	}
	return out
}

// apply is prd as the package is written from it: the document's files first
// among its relevant files, each once, whatever files the phase named or left
// out, and the document's profile, when it names one, in place of the
// phase's. It is applied to every PRD a package is built from, after the
// phase and any review, so neither can take away what the document says.
func (d *documentInput) apply(prd PRD) PRD {
	if d == nil {
		return prd
	}
	if d.hasProfile {
		prd.Profile = d.profile
	}
	files := slices.Clone(d.files)
	for _, f := range prd.RelevantFiles {
		if !slices.ContainsFunc(files, func(g RelevantFile) bool { return g.Path == path.Clean(f.Path) }) {
			files = append(files, f)
		}
	}
	prd.RelevantFiles = files
	return prd
}

// block is what the PRD phase is told of the document beyond its render,
// which shows no refs: the files to read first, the packages the work builds
// on, and the decisions it may revisit. It is "" for no document.
func (d *documentInput) block() string {
	if d == nil {
		return ""
	}
	var b strings.Builder
	if len(d.files) > 0 {
		b.WriteString("\n## Files to read first\n\nThe PRD document points at these files of the repository. Read them " +
			"before the rest of the code; they are among the package's relevant files whatever you submit.\n\n")
		for _, f := range d.files {
			fmt.Fprintf(&b, "- `%s` — %s\n", f.Path, f.Why)
		}
	}
	if len(d.packages) > 0 {
		b.WriteString("\n## Packages the work builds on\n\nThe PRD document points at these packages, and the package's " +
			"tasks will depend on each of them. Say what the work takes from them.\n\n")
		for _, dir := range d.packages {
			fmt.Fprintf(&b, "- `%s`\n", dir)
		}
	}
	b.WriteString(d.decisions)
	return b.String()
}

// provisionalDecisionsBlock names the provisional decisions of doc's
// decisions section, by question and answer, as ones the PRD phase may
// revisit: the author answered them for now, and the code may show a better
// answer. It is "" when doc has none.
func provisionalDecisionsBlock(doc *prddoc.Document) string {
	var b strings.Builder
	for _, s := range doc.Sections {
		if s.Kind != "decisions" {
			continue
		}
		for _, it := range s.Items {
			if it.State != "provisional" {
				continue
			}
			entry := strings.TrimSpace(it.Text)
			if title := strings.TrimSpace(it.Title); title != "" {
				entry = strings.TrimSpace("**" + title + "** " + entry)
			}
			b.WriteString("- " + strings.ReplaceAll(entry, "\n", "\n  ") + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n## Provisional decisions\n\nThe PRD document answers these questions provisionally. Each is a decision " +
		"you may revisit where the code shows a better answer; say so under Design Decisions when you do.\n\n" + b.String()
}

// checkDocumentIntent is the PRD tool's rejection of a body whose Intent
// section is not the PRD document's intent, and ok when it is or the run has
// no document. The section is read as afspec reads it for the intent hash,
// on the body as it will be written, so the empty lines around it do not
// count. It is turned back rather than replaced: a phase that does not see
// the rule would not know that the rest of its PRD must fit that intent.
func checkDocumentIntent(body string, d *documentInput) (core.ToolResult, bool) {
	if d == nil {
		return core.ToolResult{}, true
	}
	got, err := afspec.ComputeIntentHash(normalizeBody(body))
	want, wantErr := afspec.ComputeIntentHash("## Intent\n" + d.intent + "\n")
	if err == nil && wantErr == nil && got == want {
		return core.ToolResult{}, true
	}
	return core.ErrResult("intent_not_verbatim", "the body's '## Intent' section must be the PRD document's intent, "+
		"verbatim: the package keeps the intent its author wrote, and the rest of the PRD must fit it. Write the "+
		"section's text exactly as follows, and nothing else:\n\n"+strings.TrimSpace(d.intent)), false
}

// warnDraftDocument records that the run goes on from a document its author
// has not marked ready: a draft is a warning, not a refusal, once its must
// lines pass.
func warnDraftDocument(o Options) {
	doc := o.Input.Document
	if doc == nil || doc.Status == "ready" {
		return
	}
	status := fmt.Sprintf("its status is %q", doc.Status)
	if doc.Status == "" {
		status = "it has no status"
	}
	o.Run.Warn(cli.WarnPRDStatusDraft, "low", "the PRD document %s is not marked ready (%s); the run goes on from it", o.Input.Origin, status)
}
