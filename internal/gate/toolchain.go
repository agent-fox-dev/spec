package gate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// toolchains are the programs whose version is part of a gate's key, each
// for a project that holds one of its marker files: a pass under one version
// of the compiler or interpreter says nothing of another (ADR 22).
var toolchains = []struct {
	markers []string
	argv    []string
}{
	{[]string{"go.mod"}, []string{"go", "version"}},
	{[]string{"Cargo.toml"}, []string{"rustc", "--version"}},
	{[]string{"package.json"}, []string{"node", "--version"}},
	{[]string{"pyproject.toml", "setup.py", "requirements.txt"}, []string{"python3", "--version"}},
}

// toolchainTimeout is how long one version command may take.
const toolchainTimeout = 5 * time.Second

// Toolchain is the version of every toolchain the project in dirs uses, as
// each reports it, joined in a fixed order: "" for a project with none of the
// marker files. dirs are the directory the gate's commands run in and the
// top of its work tree. A toolchain that cannot be asked (not installed, or
// it fails) is named with that, so that installing it is a change of key too.
func Toolchain(dirs ...string) string {
	var used [][]string
	for _, tc := range toolchains {
		if slices.ContainsFunc(dirs, func(dir string) bool {
			return slices.ContainsFunc(tc.markers, func(m string) bool {
				info, err := os.Stat(filepath.Join(dir, m))
				return err == nil && !info.IsDir()
			})
		}) {
			used = append(used, tc.argv)
		}
	}
	// The probes run on every gate call, a reused one included, so they run
	// together and the call waits for the slowest, not for their sum.
	out := make([]string, len(used))
	var wg sync.WaitGroup
	for i, argv := range used {
		wg.Go(func() { out[i] = toolchainVersion(dirs[0], argv) })
	}
	wg.Wait()
	return strings.Join(out, "; ")
}

// toolchainVersion is the first line a version command prints, run in dir so
// that a version the directory pins (a toolchain line, a version file) is the
// one reported.
func toolchainVersion(dir string, argv []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), toolchainTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return argv[0] + ": not available"
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(line)
}
