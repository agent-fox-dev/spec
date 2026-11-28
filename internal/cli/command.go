package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/agent-fox-dev/spec/afspec"
)

// UsageFailure is the failure of a call refused before it ran: stage and
// category usage, the error's text, and the hint that names the valid values
// when there is one.
func UsageFailure(err error, hint *FixHint) *ErrorInfo {
	return &ErrorInfo{Stage: "usage", Category: "usage", Message: err.Error(), FixHint: hint}
}

// SelfDescription is the document a command's --schema prints in place of
// running.
type SelfDescription struct {
	Tool        string         `json:"tool"`
	Description string         `json:"description"`
	Input       SelfDescribeIn `json:"input"`
	Flags       SchemaObject   `json:"flags"`
	Result      SchemaObject   `json:"result"`
	ExitCodes   map[int]string `json:"exit_codes"`
}

// SelfDescribeIn describes the one positional input of a command.
type SelfDescribeIn struct {
	Description string   `json:"description"`
	Examples    []string `json:"examples"`
}

// ResolveRoot makes the --dir of a call absolute, refuses one that is not a
// directory, and resolves the spec root under it from the --specs-dir flag.
func ResolveRoot(dir, specsDirFlag string) (root, specsDir string, err error) {
	root, err = filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("resolving --dir %q: %w", dir, err)
	}
	if info, serr := os.Stat(root); serr != nil || !info.IsDir() {
		return "", "", fmt.Errorf("--dir %s is not a directory", root)
	}
	return root, afspec.ResolveSpecsDir(specsDirFlag, root), nil
}
