package prddoc

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// SchemaURL is the $id of the schema a document follows.
const SchemaURL = "https://agent-fox.dev/schemas/prd.v1.json"

// schemaJSON is the format's schema, a copy of
// specification/schemas/prd.v1.json kept byte for byte.
//
//go:embed schemas/prd.v1.json
var schemaJSON []byte

var compiled struct {
	once   sync.Once
	schema *jsonschema.Schema
	err    error
}

// schema compiles the embedded schema once.
func schema() (*jsonschema.Schema, error) {
	compiled.once.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
		if err != nil {
			compiled.err = fmt.Errorf("the embedded prd.v1.json is not JSON: %w", err)
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(SchemaURL, doc); err != nil {
			compiled.err = fmt.Errorf("the embedded prd.v1.json: %w", err)
			return
		}
		compiled.schema, compiled.err = c.Compile(SchemaURL)
	})
	return compiled.schema, compiled.err
}

// Problem is one value of a document that does not follow the schema.
type Problem struct {
	// Pointer is the JSON pointer of the value; the empty string is the
	// document itself.
	Pointer string
	// Message says what is wrong with the value, without its pointer.
	Message string
}

// String is the problem as a message names it: the pointer, quoted so that
// the document's own is seen as "", and what is wrong.
func (p Problem) String() string { return strconv.Quote(p.Pointer) + ": " + p.Message }

// LoadError is why Load refused a file. Exactly one of three holds: the file
// could not be read (Err), it is not JSON (NotJSON, with the parser's error
// in Err), or it does not validate against the schema (Problems).
type LoadError struct {
	File    string
	NotJSON bool
	Err     error
	// Problems are every value that fails the schema, in pointer order, each
	// pointer and message once.
	Problems []Problem
}

func (e *LoadError) Error() string {
	switch {
	case e.NotJSON:
		return fmt.Sprintf("%s is not JSON: %v", e.File, e.Err)
	case len(e.Problems) > 0:
		parts := make([]string, len(e.Problems))
		for i, p := range e.Problems {
			parts[i] = p.String()
		}
		return fmt.Sprintf("%s does not follow prd.v1.json: %s", e.File, strings.Join(parts, "; "))
	default:
		return fmt.Sprintf("%s could not be read: %v", e.File, e.Err)
	}
}

func (e *LoadError) Unwrap() error { return e.Err }

// maxProblems is how many schema failures LoadMessage lists before it says
// how many more there are: one wrong value can fail many branches of the
// schema, and the message has to stay readable.
const maxProblems = 20

// LoadMessage is how a command words why Load refused a file: for a file
// that does not validate, every value that fails the schema by its pointer,
// at most twenty of them and then how many more there are; for any other
// error, the error itself.
func LoadMessage(err error) string {
	var le *LoadError
	if !errors.As(err, &le) || len(le.Problems) == 0 {
		return err.Error()
	}
	shown := le.Problems[:min(len(le.Problems), maxProblems)]
	parts := make([]string, len(shown))
	for i, p := range shown {
		parts[i] = p.String()
	}
	count := fmt.Sprintf("%d errors", len(le.Problems))
	if len(le.Problems) == 1 {
		count = "1 error"
	}
	msg := fmt.Sprintf("%s does not follow prd.v1.json (%s): %s", le.File, count, strings.Join(parts, "; "))
	if more := len(le.Problems) - len(shown); more > 0 {
		msg += fmt.Sprintf("; and %d more", more)
	}
	return msg
}

// Load reads the document at path. It refuses a file that is not JSON, or
// that does not validate against prd.v1.json, with a *LoadError, and reads it
// no further.
func Load(path string) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &LoadError{File: path, Err: err}
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, &LoadError{File: path, NotJSON: true, Err: err}
	}
	sch, err := schema()
	if err != nil {
		return nil, err
	}
	if err := sch.Validate(instance); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return nil, &LoadError{File: path, Err: err}
		}
		return nil, &LoadError{File: path, Problems: problems(ve)}
	}
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, &LoadError{File: path, Err: err}
	}
	return &doc, nil
}

// problems are the leaves of a validation error, sorted by pointer and then
// by message, each once. A document with one wrong value can fail several
// branches of the schema, and the order is what keeps a long list readable.
func problems(ve *jsonschema.ValidationError) []Problem {
	var out []Problem
	var walk func(*jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		out = append(out, Problem{Pointer: pointer(e.InstanceLocation), Message: leafMessage(e)})
	}
	walk(ve)
	slices.SortFunc(out, func(a, b Problem) int {
		if c := comparePointers(a.Pointer, b.Pointer); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
	return slices.Compact(out)
}

// leafMessage is what the library says of a leaf, without the "at '<pointer>': "
// it begins with, so that the pointer is named once.
func leafMessage(e *jsonschema.ValidationError) string {
	msg := e.Error()
	if strings.HasPrefix(msg, "at '") {
		if _, rest, ok := strings.Cut(msg, "': "); ok {
			return rest
		}
	}
	return msg
}

// pointer is the JSON pointer of a location, its tokens escaped.
func pointer(tokens []string) string {
	var sb strings.Builder
	for _, tok := range tokens {
		sb.WriteByte('/')
		sb.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(tok))
	}
	return sb.String()
}

// comparePointers orders two pointers segment by segment, an index compared
// as a number, so that /items/2 comes before /items/10; a pointer comes
// before the pointers inside it.
func comparePointers(a, b string) int {
	as, bs := segments(a), segments(b)
	for i := range min(len(as), len(bs)) {
		x, y := as[i], bs[i]
		xi, xerr := strconv.Atoi(x)
		yi, yerr := strconv.Atoi(y)
		var c int
		if xerr == nil && yerr == nil {
			c = xi - yi
		} else {
			c = strings.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	return len(as) - len(bs)
}

func segments(p string) []string {
	if p == "" {
		return nil
	}
	return strings.Split(p[1:], "/")
}
