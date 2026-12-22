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

// reply is a rework's answer to one finding.
type reply struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Text   string `json:"text"`
}

// resultSchema is the published schema of a result, compiled once from the
// copy the schemas package embeds.
var resultSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	f, err := schemas.FS.Open(schemas.ImplResult)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemas.ImplResult, doc); err != nil {
		return nil, err
	}
	return c.Compile(schemas.ImplResult)
})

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
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &resultError{missing: true, path: path}
	}
	if err != nil {
		return nil, &resultError{path: path, message: err.Error()}
	}
	schema, err := resultSchema()
	if err != nil {
		return nil, fmt.Errorf("the published schema %s does not compile: %w", schemas.ImplResult, err)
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
	var r implResult
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, &resultError{path: path, message: err.Error()}
	}
	return &r, nil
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
