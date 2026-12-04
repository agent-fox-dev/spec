package main

import (
	"fmt"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/prddoc"
)

// checkDocument answers for --check: r gains the document's checklist and
// whether it is ready. It reads nothing beyond what the checklist's lines
// look at and writes nothing.
func checkDocument(r *Result, doc *prddoc.Document, root, specsDir string) {
	cl := prddoc.Check(doc, prddoc.CheckOptions{File: r.File, Root: root, SpecsDir: specsDir})
	lines := make([]envelope.PRDCheckLine, len(cl.Lines))
	for i, l := range cl.Lines {
		lines[i] = envelope.PRDCheckLine{Level: l.Level, ID: l.ID, Passed: l.Passed, About: l.About, Note: l.Note}
	}
	ready := cl.Ready
	r.Ready = &ready
	r.Checklist = lines
}

// checkSummary is the summary of a --check: the file, whether it is ready,
// and how many lines passed.
func checkSummary(r *Result) string {
	passed := 0
	for _, l := range r.Checklist {
		if l.Passed {
			passed++
		}
	}
	verdict := "not ready"
	if *r.Ready {
		verdict = "ready"
	}
	return fmt.Sprintf("specp: checked %s, %s, %d of %d passed", r.File, verdict, passed, len(r.Checklist))
}
