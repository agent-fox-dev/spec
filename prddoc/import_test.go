package prddoc

import (
	"bytes"
	"encoding/json"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// imported is the document Import reads from md under path. It fails the
// test when Import refuses md or the document does not validate against the
// schema, which only Load checks, from a file.
func imported(t *testing.T, md, path string) *Document {
	t.Helper()
	doc, err := Import([]byte(md), path)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(write(t, string(b))); err != nil {
		t.Fatalf("the imported document does not validate: %v\n%s", err, b)
	}
	return doc
}

// texts are the section texts and the item titles and texts of doc, nested
// items included.
func texts(doc *Document) []string {
	var out []string
	var walk func([]Item)
	walk = func(items []Item) {
		for _, it := range items {
			out = append(out, it.Title, it.Text)
			walk(it.Items)
		}
	}
	for _, s := range doc.Sections {
		out = append(out, s.Title, s.Text)
		walk(s.Items)
	}
	return out
}

// countItems is how many items doc holds, nested items included.
func countItems(doc *Document) int {
	n := 0
	var walk func([]Item)
	walk = func(items []Item) {
		n += len(items)
		for _, it := range items {
			walk(it.Items)
		}
	}
	for _, s := range doc.Sections {
		walk(s.Items)
	}
	return n
}

// The document carries the schema's URL, version 1, the title, the status
// draft and the path as it was given, with / separators; its id and name come
// from a file named NN-name.md whose name the schema accepts, and it has no
// timestamps, so one file imported twice marshals to the same bytes.
func TestImport_SetsTheMembersOfTheDocument(t *testing.T) {
	md := "# Keep a PRD as a document\n\n## Intent\n\nWhy the work is worth doing.\n"
	for _, tc := range []struct {
		path, source, id, name string
	}{
		{"10-keep-a-prd.md", "10-keep-a-prd.md", "10", "keep-a-prd"},
		{"007-x.md", "007-x.md", "007", "x"},
		{"notes.md", "notes.md", "", ""},
		{"10-Keep_A.md", "10-Keep_A.md", "", ""},
		{filepath.FromSlash("docs/prd/10-a-b.md"), "docs/prd/10-a-b.md", "10", "a-b"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			doc := imported(t, md, tc.path)
			if doc.Schema != SchemaURL || doc.SchemaVersion != 1 || doc.Status != "draft" {
				t.Errorf("$schema %q, schema_version %d, status %q", doc.Schema, doc.SchemaVersion, doc.Status)
			}
			if doc.Title != "Keep a PRD as a document" || doc.Source != tc.source {
				t.Errorf("title %q, source %q; want %q", doc.Title, doc.Source, tc.source)
			}
			if doc.ID != tc.id || doc.Name != tc.name {
				t.Errorf("id %q, name %q; want %q, %q", doc.ID, doc.Name, tc.id, tc.name)
			}
			first, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			again, err := json.Marshal(imported(t, md, tc.path))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(first, again) {
				t.Errorf("two imports differ:\n%s\n%s", first, again)
			}
			var members map[string]json.RawMessage
			if err := json.Unmarshal(first, &members); err != nil {
				t.Fatal(err)
			}
			want := []string{"$schema", "schema_version", "sections", "source", "status", "title"}
			if tc.id != "" {
				want = append(want, "id", "name")
			}
			slices.Sort(want)
			if got := slices.Sorted(maps.Keys(members)); !slices.Equal(got, want) {
				t.Errorf("members %v; want %v", got, want)
			}
		})
	}
}

// Each ## heading starts a section that runs to the next one, in the file's
// order; the ten headings of the format give their kinds and fixed ids,
// whatever their case and the white space around them.
func TestImport_ReadsEachSectionByItsHeading(t *testing.T) {
	type want struct{ id, kind string }
	for _, tc := range []struct {
		name     string
		headings []string
		want     []want
	}{
		{"the ten headings in the format's order",
			[]string{"Intent", "Goals", "Non-goals", "Background", "Requirements", "Design Decisions",
				"Sequencing", "Dependencies", "Verified External API", "Glossary"},
			[]want{{"intent", "intent"}, {"goals", "goals"}, {"non-goals", "non_goals"}, {"background", "background"},
				{"requirements", "requirements"}, {"decisions", "decisions"}, {"split", "split"},
				{"dependencies", "dependencies"}, {"external-api", "external_api"}, {"glossary", "glossary"}}},
		{"shuffled, in other cases and with white space around them",
			[]string{"glossary", "NON-GOALS", " Design decisions  ", "Intent", "verified external api",
				"SEQUENCING", "Requirements ", "dependencies", "Background", "goals"},
			[]want{{"glossary", "glossary"}, {"non-goals", "non_goals"}, {"decisions", "decisions"}, {"intent", "intent"},
				{"external-api", "external_api"}, {"split", "split"}, {"requirements", "requirements"},
				{"dependencies", "dependencies"}, {"background", "background"}, {"goals", "goals"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			b.WriteString("# A PRD\n")
			for _, h := range tc.headings {
				b.WriteString("\n## " + h + "\n\nThe text under " + strings.TrimSpace(h) + ".\n")
			}
			doc := imported(t, b.String(), "10-a-prd.md")
			var got []want
			for _, s := range doc.Sections {
				got = append(got, want{s.ID, s.Kind})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("sections %v; want %v", got, tc.want)
			}
			for i, s := range doc.Sections {
				if wantText := "The text under " + strings.TrimSpace(tc.headings[i]) + "."; s.Text != wantText {
					t.Errorf("section %s holds %q; want %q", s.ID, s.Text, wantText)
				}
			}
		})
	}
}

// A heading that is none of the ten, or the heading of a kind an earlier
// section already has, is a custom section titled with the heading, its id
// the slug of that title, unique in the document.
func TestImport_MakesAnyOtherHeadingACustomSection(t *testing.T) {
	type want struct{ id, kind, title string }
	intent := want{"intent", "intent", ""}
	for _, tc := range []struct {
		name string
		md   string
		want []want
	}{
		{"a heading of its own", "# T\n\n## Intent\n\nWhy.\n\n## Documentation\n\nThe docs.\n",
			[]want{intent, {"documentation", "custom", "Documentation"}}},
		{"a heading of several words", "# T\n\n## Intent\n\nWhy.\n\n## What is given up\n\nSpeed.\n",
			[]want{intent, {"what-is-given-up", "custom", "What is given up"}}},
		{"a heading in title case", "# T\n\n## Intent\n\nWhy.\n\n## Open Questions\n\nNone.\n",
			[]want{intent, {"open-questions", "custom", "Open Questions"}}},
		{"a kind's heading a second time", "# T\n\n## Goals\n\n- One.\n\n## Goals\n\n- Two.\n",
			[]want{{"goals", "goals", ""}, {"goals-2", "custom", "Goals"}}},
		{"a kind whose id an earlier custom section took", "# T\n\n## Split\n\nBy hand.\n\n## Sequencing\n\nIn order.\n",
			[]want{{"split", "custom", "Split"}, {"split-2", "split", ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, tc.md, "10-t.md")
			var got []want
			for _, s := range doc.Sections {
				got = append(got, want{s.ID, s.Kind, s.Title})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("sections %v; want %v", got, tc.want)
			}
		})
	}
}

// Text between the title and the first ## heading is kept, as the text of
// a custom section preamble placed first; empty lines alone are not.
func TestImport_KeepsTheTextBeforeTheFirstSectionAsThePreamble(t *testing.T) {
	intent := Section{ID: "intent", Kind: "intent", Text: "Why."}
	for _, tc := range []struct {
		name string
		md   string
		want []Section
	}{
		{"a status line", "# T\n\n**Status:** draft\n\n## Intent\n\nWhy.\n",
			[]Section{{ID: "preamble", Kind: "custom", Title: "Preamble", Text: "**Status:** draft"}, intent}},
		{"empty lines only", "# T\n\n\n## Intent\n\nWhy.\n", []Section{intent}},
		{"text and no section", "# T\n\nOnly text,\non two lines.\n",
			[]Section{{ID: "preamble", Kind: "custom", Title: "Preamble", Text: "Only text,\non two lines."}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, tc.md, "10-t.md")
			if !reflect.DeepEqual(doc.Sections, tc.want) {
				t.Errorf("sections %+v; want %+v", doc.Sections, tc.want)
			}
		})
	}
}

// A line inside a fenced block, opened by three or more backticks or
// tildes and closed by a fence of the same character at least as long, is
// text: no title, section, area or list entry starts there, and the block
// stands whole, fences included, in the text it belongs to.
func TestImport_ReadsNothingInsideAFencedBlock(t *testing.T) {
	inside := "# not a title\n## Not a section\n### Not an area\n- not an entry\n1. not a decision"
	prd := func(block string) string {
		return "# T\n\n## Intent\n\nWhy.\n\n## Requirements\n\n### An area\n\nBefore the block.\n\n" + block +
			"\n\nAfter the block.\n\n## Goals\n\n- A goal.\n"
	}
	without := imported(t, prd(""), "10-t.md")
	for _, tc := range []struct{ name, block string }{
		{"backticks", "```\n" + inside + "\n```"},
		{"tildes", "~~~md\n" + inside + "\n~~~"},
		{"four backticks around a line of three", "````\n```\n" + inside + "\n```\n````"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, prd(tc.block), "10-t.md")
			if len(doc.Sections) != len(without.Sections) || countItems(doc) != countItems(without) {
				t.Errorf("%d sections and %d items; without the block %d and %d",
					len(doc.Sections), countItems(doc), len(without.Sections), countItems(without))
			}
			if doc.Title != "T" {
				t.Errorf("title %q", doc.Title)
			}
			if !slices.ContainsFunc(texts(doc), func(s string) bool { return strings.Contains(s, tc.block) }) {
				t.Errorf("no text holds the block whole:\n%q", texts(doc))
			}
		})
	}
}

// The intent section is its whole body as text, less the empty lines
// around it, byte for byte, with no items, whatever the body holds.
func TestImport_KeepsTheIntentBodyAsItsText(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"one paragraph", "Why the work\nis worth doing."},
		{"two paragraphs", "Why the work is worth doing.\n\nAnd for whom."},
		{"a paragraph and a list", "Why the work is worth doing:\n\n- for one reason;\n- for another."},
		{"trailing spaces inside a line", "A line with trailing spaces  \nand the line after it."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Intent\n\n\n"+tc.body+"\n\n\n## Goals\n\n- A goal.\n", "10-t.md")
			s := doc.Sections[0]
			if s.ID != "intent" || s.Text != tc.body || len(s.Items) != 0 {
				t.Errorf("section %s, text %q, %d items; want intent, %q, none", s.ID, s.Text, len(s.Items), tc.body)
			}
		})
	}
}

// A first line that is an HTML comment, as a render opens with, is skipped:
// the title after it is read and the comment is in no text.
func TestImport_SkipsAnOpeningHTMLComment(t *testing.T) {
	md := Render(document(
		Section{ID: "intent", Kind: "intent", Text: "Why the work is worth doing."},
		Section{ID: "notes", Kind: "custom", Title: "Notes", Text: "Some notes."},
	), "10-name.prd.json")
	doc := imported(t, md, "10-name.md")
	if doc.Title != "A document" || len(doc.Sections) != 2 {
		t.Errorf("title %q, %d sections; want A document, 2", doc.Title, len(doc.Sections))
	}
	if slices.ContainsFunc(texts(doc), func(s string) bool { return strings.Contains(s, "Generated from") }) {
		t.Errorf("a text holds the comment: %q", texts(doc))
	}
}
