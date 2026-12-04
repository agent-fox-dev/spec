package prddoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Document is a PRD document: its header and its sections, in reading order.
type Document struct {
	Schema        string    `json:"$schema,omitempty"`
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id,omitempty"`
	Name          string    `json:"name,omitempty"`
	Title         string    `json:"title"`
	Status        string    `json:"status,omitempty"`
	CreatedAt     string    `json:"created_at,omitempty"`
	UpdatedAt     string    `json:"updated_at,omitempty"`
	Source        string    `json:"source,omitempty"`
	Profile       string    `json:"profile,omitempty"`
	Sections      []Section `json:"sections"`

	// Extensions are the document's x- keys, by key, as they were read.
	Extensions map[string]json.RawMessage `json:"-"`
}

// Section is one section of a document: prose, a list of items, or both.
type Section struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	Items []Item `json:"items,omitempty"`

	// Extensions are the section's x- keys, by key, as they were read.
	Extensions map[string]json.RawMessage `json:"-"`
}

// Item is one piece of a section: a goal, a non-goal, a requirement area, a
// decision, a part of a split, a dependency, an external package, a term.
type Item struct {
	ID        string   `json:"id"`
	Title     string   `json:"title,omitempty"`
	Text      string   `json:"text,omitempty"`
	Tag       string   `json:"tag,omitempty"`
	State     string   `json:"state,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	By        string   `json:"by,omitempty"`
	Covers    []string `json:"covers,omitempty"`
	After     []string `json:"after,omitempty"`
	Suggested bool     `json:"suggested,omitempty"`
	Refs      []Ref    `json:"refs,omitempty"`
	Items     []Item   `json:"items,omitempty"`

	// Extensions are the item's x- keys, by key, as they were read.
	Extensions map[string]json.RawMessage `json:"-"`
}

// Ref is a typed pointer from an item: to another item, a file, a spec, a
// PRD, an ADR, a package or a URL.
type Ref struct {
	To      string `json:"to"`
	Target  string `json:"target"`
	Version string `json:"version,omitempty"`
	Note    string `json:"note,omitempty"`

	// Extensions are the ref's x- keys, by key, as they were read.
	Extensions map[string]json.RawMessage `json:"-"`
}

// The x- keys are an application's own data (ADR 18): the format gives them
// no meaning, and a tool that reads and writes a document keeps them. Each
// type reads its own members with an alias, which has no methods, and its x-
// keys from the same object; it writes them back after its own members,
// sorted by key, so equal documents marshal to equal bytes.

func (d *Document) UnmarshalJSON(data []byte) error {
	type plain Document
	return unmarshalExtended(data, (*plain)(d), &d.Extensions)
}

func (d Document) MarshalJSON() ([]byte, error) {
	type plain Document
	if d.Sections == nil {
		d.Sections = []Section{} // a document always has its sections
	}
	return marshalExtended(plain(d), d.Extensions)
}

func (s *Section) UnmarshalJSON(data []byte) error {
	type plain Section
	return unmarshalExtended(data, (*plain)(s), &s.Extensions)
}

func (s Section) MarshalJSON() ([]byte, error) {
	type plain Section
	return marshalExtended(plain(s), s.Extensions)
}

func (it *Item) UnmarshalJSON(data []byte) error {
	type plain Item
	return unmarshalExtended(data, (*plain)(it), &it.Extensions)
}

func (it Item) MarshalJSON() ([]byte, error) {
	type plain Item
	return marshalExtended(plain(it), it.Extensions)
}

func (r *Ref) UnmarshalJSON(data []byte) error {
	type plain Ref
	return unmarshalExtended(data, (*plain)(r), &r.Extensions)
}

func (r Ref) MarshalJSON() ([]byte, error) {
	type plain Ref
	return marshalExtended(plain(r), r.Extensions)
}

// unmarshalExtended reads data into v, and its x- keys into ext; ext stays
// nil when there are none.
func unmarshalExtended(data []byte, v any, ext *map[string]json.RawMessage) error {
	if err := json.Unmarshal(data, v); err != nil {
		return err
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return err
	}
	*ext = nil
	for k, raw := range members {
		if !strings.HasPrefix(k, "x-") {
			continue
		}
		// Kept compact, as a marshal writes it, so that a value reads back
		// the same after a marshal.
		var value bytes.Buffer
		if err := json.Compact(&value, raw); err != nil {
			return err
		}
		if *ext == nil {
			*ext = map[string]json.RawMessage{}
		}
		(*ext)[k] = value.Bytes()
	}
	return nil
}

// marshalExtended writes v, an object, with the members of ext appended in
// key order. It leaves <, > and & as they are: the texts are Markdown that
// people read in the file, and an encoder that wants them escaped escapes
// them itself, while one that does not cannot undo an escape written here.
func marshalExtended(v any, ext map[string]json.RawMessage) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	b := bytes.TrimSuffix(out.Bytes(), []byte{'\n'})
	if len(ext) == 0 {
		return b, nil
	}
	var buf bytes.Buffer
	buf.Write(b[:len(b)-1]) // the object without its closing brace
	for _, k := range slices.Sorted(maps.Keys(ext)) {
		if buf.Len() > 1 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		if err := json.Compact(&buf, ext[k]); err != nil {
			return nil, fmt.Errorf("the value of %s is not JSON: %w", k, err)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
