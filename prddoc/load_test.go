package prddoc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// write puts content in dir/10-doc.prd.json and returns the path.
func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "10-doc.prd.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The x- keys of the document, a section, an item, a nested item and a ref
// are kept through a load, and a marshal writes them back, so the marshalled
// document reads back as the same document.
func TestLoad_KeepsExtensionKeysThroughAMarshal(t *testing.T) {
	path := write(t, `{
  "schema_version": 1, "title": "A document", "x-app": {"rev": 3},
  "sections": [{"id": "requirements", "kind": "requirements", "x-thread": "s1", "items": [
    {"id": "area", "title": "An area", "x-thread": [1, 2], "items": [{"id": "nested", "text": "One.", "x-seen": true}],
     "refs": [{"to": "file", "target": "afspec/load.go", "x-line": 12}]}]}]}`)
	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	item := doc.Sections[0].Items[0]
	for what, got := range map[string]json.RawMessage{
		"document":    doc.Extensions["x-app"],
		"section":     doc.Sections[0].Extensions["x-thread"],
		"item":        item.Extensions["x-thread"],
		"nested item": item.Items[0].Extensions["x-seen"],
		"ref":         item.Refs[0].Extensions["x-line"],
	} {
		if len(got) == 0 {
			t.Errorf("the %s lost its x- key", what)
		}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"x-app":{"rev":3}`, `"x-thread":"s1"`, `"x-thread":[1,2]`, `"x-seen":true`, `"x-line":12`} {
		if !bytes.Contains(b, []byte(key)) {
			t.Errorf("the marshalled document does not hold %s:\n%s", key, b)
		}
	}
	var back Document
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&back, doc) {
		t.Errorf("the marshalled document reads back differently:\n%+v\n%+v", back, *doc)
	}
}

// A schema failure lists every failing value, not only the first 20, sorted
// by pointer with an index compared as a number, and each once.
func TestLoad_ListsEveryProblemInPointerOrder(t *testing.T) {
	var items []string
	for i := range 12 {
		items = append(items, fmt.Sprintf(`{"id": "Bad-%d", "text": "x"}`, i))
	}
	path := write(t, `{"schema_version": 1, "title": "A document", "sections": [
  {"id": "goals", "kind": "goals", "items": [`+strings.Join(items, ",")+`]}]}`)
	_, err := Load(path)
	var le *LoadError
	if !errors.As(err, &le) {
		t.Fatalf("error %v is not a *LoadError", err)
	}
	if le.File != path || le.NotJSON {
		t.Errorf("file %q not JSON %v", le.File, le.NotJSON)
	}
	var got []string
	for _, p := range le.Problems {
		got = append(got, p.Pointer)
		if p.Message == "" || strings.Contains(p.Message, p.Pointer) {
			t.Errorf("the message of %s is %q: it should say what is wrong, without the pointer", p.Pointer, p.Message)
		}
	}
	var want []string
	for i := range 12 {
		want = append(want, fmt.Sprintf("/sections/0/items/%d/id", i))
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pointers\n%v\nwant\n%v", got, want)
	}
}

// A file that is not JSON is told apart from one that does not validate.
func TestLoad_RefusesAFileThatIsNotJSON(t *testing.T) {
	_, err := Load(write(t, `{"schema_version": 1,`))
	var le *LoadError
	if !errors.As(err, &le) || !le.NotJSON || len(le.Problems) != 0 || !strings.Contains(err.Error(), "not JSON") {
		t.Errorf("error %v", err)
	}
}

// The schema Load validates against is the format's own: the embedded copy
// holds the same bytes as the one under specification/schemas.
func TestEmbeddedSchema_IsTheSpecificationsSchema(t *testing.T) {
	canonical, err := os.ReadFile(filepath.Join("..", "specification", "schemas", "prd.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := os.ReadFile(filepath.Join("schemas", "prd.v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(canonical, embedded) {
		t.Error("prddoc/schemas/prd.v1.json differs from specification/schemas/prd.v1.json: copy the canonical schema over it")
	}
}
