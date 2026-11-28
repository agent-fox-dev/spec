package schemas

import (
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// finding is one finding of source review with an id and a text, changed by
// the key-value pairs given (a nil value removes the member).
func finding(kv ...any) map[string]any {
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

func TestFindingsSchema_AcceptsAFindingsFile(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-spec-findings.v1.json")
	for _, c := range []struct {
		name string
		file []any
	}{
		{"a review finding with id and text only", []any{finding()}},
		{"a finding of a person about a criterion", []any{finding("source", "person", "criterion", "REQ-2.3")}},
		{"a finding about a task", []any{finding("task", 4)}},
		{"findings mixing the forms", []any{
			finding("id", "f1"),
			finding("source", "person", "criterion", "REQ-12.10"),
			finding("id", "f3", "task", 1),
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := validateDocument(t, schema, compileErr, c.file); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestFindingsSchema_RefusesAFileThatIsNotFindings(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-spec-findings.v1.json")
	// Each broken finding follows a sound one, so the error must name the
	// second entry, '/1', and its member.
	for _, c := range []struct {
		name   string
		broken map[string]any
		member string
	}{
		{"a finding without id", finding("id", nil), "id"},
		{"a finding without source", finding("source", nil), "source"},
		{"a finding without text", finding("text", nil), "text"},
		{"a finding with an empty id", finding("id", ""), "id"},
		{"a finding with an empty text", finding("text", ""), "text"},
		{"a finding from another source", finding("source", "gate"), "source"},
		{"a criterion without its number", finding("criterion", "REQ-2"), "criterion"},
		{"a criterion without its REQ prefix", finding("criterion", "2.3"), "criterion"},
		{"task zero", finding("task", 0), "task"},
		{"a task given as a string", finding("task", "4"), "task"},
		{"a finding about both a criterion and a task", finding("criterion", "REQ-2.3", "task", 4), "task"},
		{"a finding with a member the schema does not name", finding("severity", "high"), "severity"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateDocument(t, schema, compileErr, []any{finding("id", "f1"), c.broken})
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
		{"an object in place of the array", finding(), "want array"},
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
