package specrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/agent-fox-dev/spec/specification/schemas"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// implResult is what specrun reads of the result file an af-impl session in
// a controller's mode writes, valid against the published schema.
type implResult struct {
	Mode    string `json:"mode"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
	Package *struct {
		Title string `json:"title"`
	} `json:"package"`
	Branch    string          `json:"branch"`
	Head      string          `json:"head"`
	Summary   string          `json:"summary"`
	Run       json.RawMessage `json:"run"`
	OpenItems []openItem      `json:"open_items"`
	Findings  *struct {
		Binding int `json:"binding"`
		Other   int `json:"other"`
	} `json:"findings"`
	Replies []reply `json:"replies"`
}

// openItem is one open item of a result: what a landing files as an issue.
type openItem struct {
	Kind     string   `json:"kind"`
	Severity string   `json:"severity,omitempty"`
	Awaits   string   `json:"awaits,omitempty"`
	Title    string   `json:"title"`
	Missing  string   `json:"missing"`
	Why      string   `json:"why"`
	IDs      []string `json:"ids"`
	Evidence []string `json:"evidence"`
	ADR      string   `json:"adr,omitempty"`
	Closes   string   `json:"closes"`
}

// finding is one objection a rework answers: one a review wrote, kept as it
// was written, or one specrun writes for a merge that conflicted or a merged
// tree that failed its checks.
type finding struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Text      string `json:"text"`
	Criterion string `json:"criterion,omitempty"`
	Output    string `json:"output,omitempty"`
	Binding   bool   `json:"binding"`
	raw       json.RawMessage
}

// MarshalJSON writes a review's finding as the review wrote it.
func (f finding) MarshalJSON() ([]byte, error) {
	if f.raw != nil {
		return f.raw, nil
	}
	type plain finding
	return json.Marshal(plain(f))
}

// reply is a rework's answer to one finding.
type reply struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Text   string `json:"text"`
}

// compiled holds each published schema specrun validates against, compiled
// once from the copy the schemas package embeds, by file name.
var compiled sync.Map

// schemaOf is the published schema of the file name, compiled.
func schemaOf(name string) (*jsonschema.Schema, error) {
	once, _ := compiled.LoadOrStore(name, sync.OnceValues(func() (*jsonschema.Schema, error) {
		f, err := schemas.FS.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		doc, err := jsonschema.UnmarshalJSON(f)
		if err != nil {
			return nil, err
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(name, doc); err != nil {
			return nil, err
		}
		return c.Compile(name)
	}))
	return once.(func() (*jsonschema.Schema, error))()
}

// resultError is why a result file could not be taken: it is missing, or
// it is not valid against the schema, at the JSON pointer of the first
// violation.
type resultError struct {
	missing bool
	path    string
	pointer string
	message string
}

func (e *resultError) Error() string {
	if e.missing {
		return e.path
	}
	return fmt.Sprintf("%s at %q: %s", e.path, e.pointer, e.message)
}

// readResult reads the result file at path and validates it against the
// published schema.
func readResult(path string) (*implResult, error) {
	b, err := readValid(path, schemas.ImplResult)
	if err != nil {
		return nil, err
	}
	var r implResult
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, &resultError{path: path, message: err.Error()}
	}
	return &r, nil
}

// readFindings reads the findings file at path, valid against the published
// schema, each finding as it was written.
func readFindings(path string) ([]finding, error) {
	b, err := readValid(path, schemas.ImplFindings)
	if err != nil {
		return nil, err
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(b, &raws); err != nil {
		return nil, &resultError{path: path, message: err.Error()}
	}
	out := make([]finding, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			return nil, &resultError{path: path, message: err.Error()}
		}
		out[i].raw = raw
	}
	return out, nil
}

// readValid reads the file at path and validates it against the published
// schema of the name.
func readValid(path, name string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &resultError{missing: true, path: path}
	}
	if err != nil {
		return nil, &resultError{path: path, message: err.Error()}
	}
	schema, err := schemaOf(name)
	if err != nil {
		return nil, fmt.Errorf("the published schema %s does not compile: %w", name, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return nil, &resultError{path: path, message: "not JSON: " + err.Error()}
	}
	if err := schema.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			return nil, firstViolation(path, ve)
		}
		return nil, &resultError{path: path, message: err.Error()}
	}
	return b, nil
}

// firstViolation is the first violation the validation found: the first
// leaf of its tree, a failed allOf or if-then being only the group of the
// violations under it, with the message the flat output gives it.
func firstViolation(path string, ve *jsonschema.ValidationError) *resultError {
	leaf := ve
	for len(leaf.Causes) > 0 {
		leaf = leaf.Causes[0]
	}
	pointer := ""
	for _, token := range leaf.InstanceLocation {
		pointer += "/" + token
	}
	keyword := "/" + strings.Join(leaf.ErrorKind.KeywordPath(), "/")
	e := &resultError{path: path, pointer: pointer, message: "not valid"}
	for _, u := range ve.BasicOutput().Errors {
		if u.InstanceLocation == pointer && strings.HasSuffix(u.KeywordLocation, keyword) && u.Error != nil {
			e.message = u.Error.String()
			break
		}
	}
	return e
}

// resultReason is the reason a step stops with for a result it could not
// take: noun names the session's result ("result", "review result",
// "rework result").
func resultReason(noun string, err error) string {
	var re *resultError
	if errors.As(err, &re) && re.missing {
		return fmt.Sprintf("no %s: %s", noun, re.path)
	}
	return fmt.Sprintf("invalid %s: %v", noun, err)
}
