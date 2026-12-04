package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
)

// markdownSuffix is how a Markdown PRD's name ends.
const markdownSuffix = ".md"

// documentFile is where the import of the Markdown PRD at md is written:
// beside it, with .prd.json in place of .md.
func documentFile(md string) string {
	return strings.TrimSuffix(md, markdownSuffix) + docSuffix
}

// checkImport refuses an --import that cannot name a Markdown PRD, before
// it is read: a positional file beside it, a value not named .md, one that
// does not exist or is no regular file, and a document beside it that the
// call would overwrite without --force (ADR 32).
func checkImport(o options, positional string) error {
	file := o.importFile
	if positional != "" {
		return fmt.Errorf("--import takes the Markdown PRD as its value and no positional file: drop %s, or read it without --import", positional)
	}
	if !strings.HasSuffix(file, markdownSuffix) {
		return fmt.Errorf("%s is not a Markdown PRD: --import takes a file whose name ends in %s (NN-name%s)", file, markdownSuffix, markdownSuffix)
	}
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s does not exist: give --import the path of a Markdown PRD", file)
	case err != nil:
		return fmt.Errorf("%s cannot be examined (%v): give --import the path of a Markdown PRD", file, err)
	case info.IsDir():
		return fmt.Errorf("%s is a directory, not a file: give --import the path of a Markdown PRD", file)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file: give --import the path of a Markdown PRD", file)
	}
	// A dry run writes nothing, so a document already there is no reason to
	// refuse it.
	if out := documentFile(file); !o.force && !o.dryRun {
		if _, err := os.Lstat(out); err == nil {
			return fmt.Errorf("%s already exists: --import never overwrites a document unasked; give --force to replace it, or --dry-run to see what would be written", out)
		}
	}
	return nil
}

// importMarkdown answers for --import: it reads the Markdown PRD into a
// document and writes it beside the Markdown, atomically, or with --dry-run
// puts it into the result and writes nothing.
func importMarkdown(o options) (int, *Result, *cli.ErrorInfo) {
	file := o.importFile
	markdown, err := os.ReadFile(file)
	if err != nil {
		return cli.ExitFailed, nil, &cli.ErrorInfo{Stage: "read", Category: "disk", Message: fmt.Sprintf("cannot read %s: %v", file, err)}
	}
	doc, err := prddoc.Import(markdown, file)
	if err != nil {
		return cli.ExitFailed, nil, &cli.ErrorInfo{Stage: "import", Category: "input", Message: fmt.Sprintf("%s: %v", file, err)}
	}
	data, err := cli.EncodeJSON(doc)
	if err != nil {
		return cli.ExitFailed, nil, &cli.ErrorInfo{Stage: "import", Category: "internal", Message: err.Error()}
	}
	out := documentFile(file)
	result := &Result{PRDResult: envelope.PRDResult{
		File:     out,
		ID:       doc.ID,
		Name:     doc.Name,
		Title:    doc.Title,
		Status:   doc.Status,
		Imported: envelope.ImportedWritten,
		DryRun:   o.dryRun,
	}}
	if o.dryRun {
		result.Document = json.RawMessage(data)
		return cli.ExitOK, result, nil
	}
	if err := cli.WriteAtomic(out, data); err != nil {
		return cli.ExitFailed, nil, &cli.ErrorInfo{Stage: "write", Category: "disk",
			Message: fmt.Sprintf("cannot write the document %s: %v", out, err)}
	}
	return cli.ExitOK, result, nil
}

// importSummary is the summary of an --import: the document's base name,
// what was done, and its title.
func importSummary(r *Result) string {
	name := filepath.Base(r.File)
	if r.DryRun {
		return fmt.Sprintf("specp: %s would be %s (dry run), %s", name, r.Imported, r.Title)
	}
	return fmt.Sprintf("specp: %s %s, %s", name, r.Imported, r.Title)
}
