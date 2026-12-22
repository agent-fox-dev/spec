package schemas

import (
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// implFinding is one finding of source review, of the kind af-impl's rework
// answers, with an id and a text, changed by the key-value pairs given (a nil
// value removes the member).
func implFinding(kv ...any) map[string]any {
	f := map[string]any{"id": "f2", "source": "review", "text": "the retry budget is not bounded"}
	for i := 0; i < len(kv); i += 2 {
		if kv[i+1] == nil {
			delete(f, kv[i].(string))
			continue
		}
		f[kv[i].(string)] = kv[i+1]
	}
	return f
}

func TestImplFindingsSchema_AcceptsAFindingsFile(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-findings.v1.json")
	for _, c := range []struct {
		name string
		file []any
	}{
		{"a gate finding with id and text only", []any{implFinding("source", "gate")}},
		{"a review finding with id and text only", []any{implFinding()}},
		{"a person finding with id and text only", []any{implFinding("source", "person")}},
		{"a health finding with id and text only", []any{implFinding("source", "health")}},
		{"a conflict finding with id and text only", []any{implFinding("source", "conflict")}},
		{"a review finding at a file and line", []any{implFinding("file", "retry/budget.go", "line", 41)}},
		{"a binding gate finding with its output", []any{implFinding("source", "gate", "output", "--- FAIL: TestBudget_CapsTheRetries", "binding", true)}},
		{"a person finding about a criterion", []any{implFinding("source", "person", "criterion", "REQ-2.3")}},
		{"a finding at a file with no line", []any{implFinding("file", "retry/budget.go")}},
		{"a finding carrying every member", []any{implFinding(
			"source", "gate", "file", "retry/budget.go", "line", 41, "criterion", "REQ-12.10",
			"output", "budget.go:41: unbounded retry", "binding", false)}},
		{"a conflict finding beside two review findings", []any{
			implFinding("id", "f1"),
			implFinding("id", "f2", "source", "conflict", "text", "the branch conflicts with main in retry/budget.go"),
			implFinding("id", "f3", "file", "retry/budget.go"),
		}},
		{"a review finding with its counterexample", []any{implFinding("counterexample", "returns the default for every input")}},
		{"a counterexample of one character", []any{implFinding("counterexample", "x")}},
		{"a counterexample of three hundred characters", []any{implFinding("counterexample", strings.Repeat("c", 300))}},
		{"a binding review finding about a criterion with its counterexample", []any{implFinding(
			"criterion", "REQ-2.3", "binding", true, "counterexample", "caps the retries at four")}},
		{"a finding about a path", []any{implFinding("criterion", "PATH-1")}},
		{"a finding about a two-digit path with its counterexample", []any{implFinding(
			"criterion", "PATH-12", "counterexample", "never calls the forge")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := validateDocument(t, schema, compileErr, c.file); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestImplFindingsSchema_RefusesAFileThatIsNotFindings(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-findings.v1.json")
	// Each broken finding follows a sound one, so the error must name the
	// second entry, '/1', and its member.
	for _, c := range []struct {
		name   string
		broken map[string]any
		member string
	}{
		{"a finding without id", implFinding("id", nil), "id"},
		{"a finding without source", implFinding("source", nil), "source"},
		{"a finding without text", implFinding("text", nil), "text"},
		{"a finding with an empty id", implFinding("id", ""), "id"},
		{"a finding with an empty text", implFinding("text", ""), "text"},
		{"a finding from another source", implFinding("source", "reviewer"), "source"},
		// The library names the member a line needs and does not have.
		{"a line without a file", implFinding("line", 41), "file"},
		{"line zero", implFinding("file", "retry/budget.go", "line", 0), "line"},
		{"a line given as a string", implFinding("file", "retry/budget.go", "line", "41"), "line"},
		{"a finding with an empty file", implFinding("file", ""), "file"},
		{"a criterion without its number", implFinding("criterion", "REQ-2"), "criterion"},
		{"a binding that is not a boolean", implFinding("binding", "yes"), "binding"},
		{"an output given as a list", implFinding("output", []any{"--- FAIL", "FAIL"}), "output"},
		{"a finding with a member the schema does not name", implFinding("severity", "high"), "severity"},
		{"an empty counterexample", implFinding("counterexample", ""), "counterexample"},
		{"a counterexample of three hundred and one characters", implFinding("counterexample", strings.Repeat("c", 301)), "counterexample"},
		{"a counterexample given as a number", implFinding("counterexample", 42), "counterexample"},
		{"a counterexample given as a list", implFinding("counterexample", []any{"x"}), "counterexample"},
		{"a path without its number", implFinding("criterion", "PATH-"), "criterion"},
		{"a path numbered as a criterion", implFinding("criterion", "PATH-1.2"), "criterion"},
		{"a path in lower case", implFinding("criterion", "path-1"), "criterion"},
		{"a criterion with a trailing letter", implFinding("criterion", "REQ-2.3x"), "criterion"},
		{"a path with a leading letter", implFinding("criterion", "xPATH-1"), "criterion"},
		{"a criterion and a path together", implFinding("criterion", "REQ-2.3 PATH-1"), "criterion"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateDocument(t, schema, compileErr, []any{implFinding("id", "f1"), c.broken})
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), "'/1") {
				t.Errorf("the error does not name the entry /1: %v", err)
			}
			if !names(err, c.member) {
				t.Errorf("the error does not name %s: %v", c.member, err)
			}
		})
	}
	// A file that is no list of findings at all is refused at its root.
	for _, c := range []struct {
		name string
		file any
		says string
	}{
		{"an object in place of the array", implFinding(), "want array"},
		{"an empty array", []any{}, "minItems"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateDocument(t, schema, compileErr, c.file)
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), "at ''") || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the error does not say %q at the root: %v", c.says, err)
			}
		})
	}
}
