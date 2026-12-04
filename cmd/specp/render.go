package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// renderFile is where the render of the document at file is written: beside
// it, with .md in place of .prd.json.
func renderFile(file string) string {
	return strings.TrimSuffix(file, docSuffix) + ".md"
}

// placeRender answers for --render: the render file is left as it is when it
// already holds markdown, and written atomically otherwise, unless dryRun
// asks only what would be done. r gains what was done; a failed write is
// the failure returned.
func placeRender(r *Result, markdown string, dryRun bool) *cli.ErrorInfo {
	path := renderFile(r.File)
	r.RenderFile = path
	r.DryRun = dryRun
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return &cli.ErrorInfo{Stage: "write", Category: "disk",
			Message: fmt.Sprintf("cannot read the render %s to compare it: %v", path, err)}
	}
	if err == nil && bytes.Equal(current, []byte(markdown)) {
		r.Rendered = envelope.RenderedUnchanged
		return nil
	}
	r.Rendered = envelope.RenderedWritten
	if dryRun {
		return nil
	}
	if err := cli.WriteAtomic(path, []byte(markdown)); err != nil {
		return &cli.ErrorInfo{Stage: "write", Category: "disk",
			Message: fmt.Sprintf("cannot write the render %s: %v", path, err)}
	}
	return nil
}
