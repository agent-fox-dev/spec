package specgen

import (
	"fmt"
	"strings"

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
