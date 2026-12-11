package specgen

import (
	"strings"
	"testing"
)

// The PRD system prompt is embedded and sent as-is: shell-escape residue in it
// reaches the model and every prompt built from it (agent-fox-dev/spec#200).
func TestPRDSystemPromptHasNoShellEscapeResidue(t *testing.T) {
	prompt := prdSystemPrompt()
	if strings.Contains(prompt, `'"'"'`) {
		t.Fatalf("the embedded prompt still holds shell-escape residue: %q", `'"'"'`)
	}
	if !strings.Contains(prompt, "project's own directive") {
		t.Fatalf("the steering sentence should read \"project's own directive\"")
	}
}
