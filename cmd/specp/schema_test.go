package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/internal/cli"
)

// --schema is the interface, generated from the flag set and the Go types.
// A change to either shows up as a diff to the golden file, which is where a
// reviewer sees the interface change. It reads no file: the input named here
// does not exist.
// UPDATE_GOLDEN=1 go test -run '^TestSchemaGolden$' ./cmd/specp regenerates it.
func TestSchemaGolden(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Main([]string{"--schema", "/nonexistent/10-name.prd.json"}, &stdout, &stderr); code != cli.ExitOK {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	golden := filepath.Join("testdata", "schema.golden.json")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, stdout.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (UPDATE_GOLDEN=1 writes it)", err)
	}
	if !bytes.Equal(stdout.Bytes(), want) {
		t.Errorf("--schema differs from %s; if the interface change is deliberate, regenerate it with UPDATE_GOLDEN=1", golden)
	}
}

// The document is usable as a tool definition: it names specp, its flags as
// a JSON Schema object, the two meta flags --schema and --version in its
// description (the flags object leaves them out, as every command's does),
// the exit codes 0, 1 and 2, and every field of the result with a
// description.
func TestSchemaDocument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Main([]string{"--schema"}, &stdout, &stderr); code != cli.ExitOK {
		t.Fatalf("code %d: %s", code, stderr.String())
	}
	var doc struct {
		Tool        string `json:"tool"`
		Description string `json:"description"`
		Input       struct {
			Description string `json:"description"`
		} `json:"input"`
		Flags struct {
			Type       string                    `json:"type"`
			Properties map[string]map[string]any `json:"properties"`
		} `json:"flags"`
		Result struct {
			Properties map[string]struct {
				Properties map[string]map[string]any `json:"properties"`
			} `json:"properties"`
		} `json:"result"`
		ExitCodes map[string]string `json:"exit_codes"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Tool != "specp" || doc.Flags.Type != "object" || !strings.Contains(doc.Input.Description, ".prd.json") {
		t.Errorf("tool %q flags %q input %q", doc.Tool, doc.Flags.Type, doc.Input.Description)
	}
	for _, code := range []string{"0", "1", "2"} {
		if doc.ExitCodes[code] == "" {
			t.Errorf("exit code %s is not described", code)
		}
	}
	if len(doc.ExitCodes) != 3 {
		t.Errorf("exit codes %v", doc.ExitCodes)
	}
	if !strings.HasSuffix(doc.Description, " "+cli.SiblingCommands) {
		t.Errorf("the description does not end with the sibling sentence: %q", doc.Description)
	}
	for _, name := range []string{"render", "dry-run"} {
		if d, _ := doc.Flags.Properties[name]["description"].(string); d == "" {
			t.Errorf("flag %s is not described", name)
		}
	}
	for _, name := range []string{"schema", "version"} {
		if !strings.Contains(doc.Description, "--"+name) {
			t.Errorf("the description does not name --%s: %q", name, doc.Description)
		}
	}
	result := doc.Result.Properties["result"].Properties
	for _, name := range []string{"file", "id", "name", "title", "status", "rendered", "render_file", "dry_run", "markdown"} {
		if d, _ := result[name]["description"].(string); d == "" {
			t.Errorf("result.%s is not described", name)
		}
	}
	for _, name := range []string{"model", "usage", "input", "side_effects"} {
		if _, ok := doc.Result.Properties[name]; ok {
			t.Errorf("envelope field %s is described, and specp never writes it", name)
		}
	}
}
