package specgen

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/internal/cli"
)

// A document whose must lines pass is written as a package whatever its
// status; a draft, or a document that says nothing of its status, is named in
// one low warning, and a ready one in none.
func TestRun_WarnsOfADraftDocumentAndGoesOn(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		warned       bool
	}{
		{"status draft", "draft", true},
		{"no status", "", true},
		{"status ready", "ready", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			o := documentOptions(t, ws, newAuthor(t, "01", "test_feature"), prdDocument(tc.status))
			res, err := Run(context.Background(), o)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if res.SpecDir == "" || !exists(filepath.Join(ws.Root(), res.SpecDir, "prd.md")) {
				t.Errorf("no package was written: %+v", res.Package)
			}
			var drafts []cli.Warning
			for _, w := range o.Run.Warnings() {
				if w.Code == cli.WarnPRDStatusDraft {
					drafts = append(drafts, w)
				}
			}
			if !tc.warned {
				if len(drafts) != 0 {
					t.Errorf("a ready document was warned of: %+v", drafts)
				}
				return
			}
			if len(drafts) != 1 || drafts[0].Severity != "low" || !strings.Contains(drafts[0].Message, o.Input.Origin) {
				t.Errorf("warnings = %+v, want one low warning naming %s", drafts, o.Input.Origin)
			}
		})
	}
}
