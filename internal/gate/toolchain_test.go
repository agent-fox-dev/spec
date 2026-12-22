package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The toolchain of a project is read from the marker files it holds, in the
// directory the commands run in or at the top of the tree: none for a
// project with no marker, and a version line, or that the program is not
// available, for each one it has.
func TestToolchain_NamesTheVersionOfEachToolchainTheProjectUses(t *testing.T) {
	plain, module, nested := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(module, "go.mod", "module example.com/m\n\ngo 1.21\n")
	sub := filepath.Join(nested, "pkg")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write(nested, "go.mod", "module example.com/n\n\ngo 1.21\n")

	if got := Toolchain(plain, plain); got != "" {
		t.Errorf("a project with no marker file has the toolchain %q; want none", got)
	}
	for name, dirs := range map[string][]string{"at the top": {module, module}, "above the directory the commands run in": {sub, nested}} {
		if got := Toolchain(dirs...); !strings.HasPrefix(got, "go version go") {
			t.Errorf("%s: toolchain %q; want go's version line", name, got)
		}
	}

	// A toolchain that is not installed is a toolchain all the same.
	write(plain, "Cargo.toml", "[package]\n")
	t.Setenv("PATH", t.TempDir())
	if got := Toolchain(plain, plain); got != "rustc: not available" {
		t.Errorf("with no rustc on PATH: %q; want it named as not available", got)
	}

	// Each toolchain the project uses is named, in the same order every time.
	for _, m := range []string{"go.mod", "package.json", "pyproject.toml"} {
		write(plain, m, "")
	}
	want := "go: not available; rustc: not available; node: not available; python3: not available"
	for range 5 {
		if got := Toolchain(plain, plain); got != want {
			t.Fatalf("with every marker and nothing on PATH: %q; want %q", got, want)
		}
	}
}
