package prddoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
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
	validates(t, doc)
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
			area := sectionOf(t, doc, "requirements").Items
			if len(area) != 1 || area[0].Title != "An area" || !strings.Contains(area[0].Text, tc.block) {
				t.Errorf("the requirement area does not hold the block whole: %+v", area)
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

// sectionOf is the section of doc with the id, or fails the test.
func sectionOf(t *testing.T, doc *Document, id string) Section {
	t.Helper()
	for _, s := range doc.Sections {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no section %s in %+v", id, doc.Sections)
	return Section{}
}

// piece is what an item says, without its id.
type piece struct{ title, text, tag, state, reason string }

// pieces are what items say, in order.
func pieces(items []Item) []piece {
	out := make([]piece, 0, len(items))
	for _, it := range items {
		out = append(out, piece{it.Title, it.Text, it.Tag, it.State, it.Reason})
	}
	return out
}

// A list section whose body is an optional text and one list to its end
// keeps the text, and each top-level entry is an item: its marker removed,
// and the indentation of its continuation lines and nested lists, the width
// of its marker, removed with it.
func TestImport_MakesEachEntryOfAListSectionAnItem(t *testing.T) {
	for _, tc := range []struct {
		name, heading, id, body, text string
		items                         []string
	}{
		{"three goals", "Goals", "goals", "- One.\n- Two.\n- Three.", "", []string{"One.", "Two.", "Three."}},
		{"entries begun by a star", "Non-goals", "non-goals", "* One.\n* Two.", "", []string{"One.", "Two."}},
		{"entries begun by a plus", "Dependencies", "dependencies", "+ One.\n+ Two.", "", []string{"One.", "Two."}},
		{"a text, then four entries", "Background", "background",
			"What there is.\n\n- One.\n- Two.\n- Three.\n- Four.", "What there is.", []string{"One.", "Two.", "Three.", "Four."}},
		{"an entry wrapped over three lines", "Goals", "goals",
			"- A goal that\n  runs over\n  three lines.", "", []string{"A goal that\nruns over\nthree lines."}},
		{"an entry with a nested list", "Goals", "goals",
			"- A goal of two parts:\n  - the first;\n  - the second.", "", []string{"A goal of two parts:\n- the first;\n- the second."}},
		{"a numbered list", "Dependencies", "dependencies", "1. Package 32.\n2. Package 33.", "", []string{"Package 32.", "Package 33."}},
		{"a numbered entry past nine, indented by its marker's width", "Dependencies", "dependencies",
			"1. One.\n2. Two.\n3. Three.\n4. Four.\n5. Five.\n6. Six.\n7. Seven.\n8. Eight.\n9. Nine.\n10. Ten,\n    wrapped.",
			"", []string{"One.", "Two.", "Three.", "Four.", "Five.", "Six.", "Seven.", "Eight.", "Nine.", "Ten,\nwrapped."}},
		{"a loose list with a paragraph in an entry", "Glossary", "glossary",
			"- One.\n\n  More on one.\n\n- Two.", "", []string{"One.\n\nMore on one.", "Two."}},
		{"a section of the author's own", "Open questions", "open-questions", "- Who?\n- When?", "", []string{"Who?", "When?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, "# T\n\n## "+tc.heading+"\n\n"+tc.body+"\n", "10-t.md")
			s := sectionOf(t, doc, tc.id)
			if s.Text != tc.text {
				t.Errorf("text %q; want %q", s.Text, tc.text)
			}
			var got []string
			for _, it := range s.Items {
				got = append(got, it.Text)
				if it.Title != "" {
					t.Errorf("item %q has the title %q", it.Text, it.Title)
				}
			}
			if !slices.Equal(got, tc.items) {
				t.Errorf("items %q; want %q", got, tc.items)
			}
		})
	}
}

// A bold run that opens an entry is its title where a colon follows it, where
// it ends inside the bold in a full stop, a question mark, an exclamation
// mark or a colon, or where it is the whole entry; one closing full stop and
// the colon after it are not part of the title. Any other bold run stays in
// the text.
func TestImport_TakesTheTitleOfAnEntryFromItsBoldLead(t *testing.T) {
	for _, tc := range []struct{ entry, title, text string }{
		{"**Automatic mirroring.** It would make hub a proxy.", "Automatic mirroring", "It would make hub a proxy."},
		{"**term**: a definition", "term", "a definition"},
		{"**Why not?** Because", "Why not?", "Because"},
		{"**Now!** At once.", "Now!", "At once."},
		{"**Ends in a colon:** what follows", "Ends in a colon:", "what follows"},
		{"**Only a title**", "Only a title", ""},
		{"**bold** words follow", "", "**bold** words follow"},
		{"plain", "", "plain"},
		{"**A list follows.**\n\n  - one;\n  - two.", "A list follows", "- one;\n- two."},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Goals\n\n- "+tc.entry+"\n", "10-t.md")
			want := []piece{{title: tc.title, text: tc.text}}
			if got := pieces(sectionOf(t, doc, "goals").Items); !slices.Equal(got, want) {
				t.Errorf("items %+v; want %+v", got, want)
			}
		})
	}
}

// A list section whose body is not an optional text and one list to its end
// keeps the body, less the empty lines around it, byte for byte as its text,
// and has no items.
func TestImport_KeepsABodyThatIsNotTextAndOneListAsText(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"a list, a paragraph, a second list", "- One.\n\nA paragraph.\n\n- Two."},
		{"a list followed by a table", "- One.\n- Two.\n\n| a | b |\n|---|---|\n| 1 | 2 |"},
		{"a list that turns into a numbered list", "- One.\n1. Two."},
		{"a paragraph only", "A paragraph,\nwrapped."},
		{"a table only", "| a | b |\n|---|---|\n| 1 | 2 |"},
		{"an empty body", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Background\n\n\n"+tc.body+"\n\n\n## Goals\n\n- A goal.\n", "10-t.md")
			s := sectionOf(t, doc, "background")
			if s.Text != tc.body || len(s.Items) != 0 {
				t.Errorf("text %q and %d items; want %q and none", s.Text, len(s.Items), tc.body)
			}
		})
	}
}

// An import infers no refs, covers, suggested marks, authors, x- keys or
// nested items: they are for a person or an assistant to add afterwards.
func TestImport_SetsNoMemberAnAuthorAddsAfterwards(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "docs", "prd", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no Markdown PRD under docs/prd: %v", err)
	}
	inputs := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		inputs[f] = string(b)
	}
	inputs["the render of the example"] = Render(exampleDoc(t), "05-push-a-workspace-branch-to-the-forge.prd.json")
	for name, md := range inputs {
		t.Run(filepath.Base(name), func(t *testing.T) {
			doc := imported(t, md, "05-push-a-workspace-branch-to-the-forge.md")
			if countItems(doc) == 0 {
				t.Fatalf("no items read")
			}
			b, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			var tree struct {
				Sections []map[string]json.RawMessage `json:"sections"`
			}
			if err := json.Unmarshal(b, &tree); err != nil {
				t.Fatal(err)
			}
			for _, s := range tree.Sections {
				var items []map[string]json.RawMessage
				if raw, ok := s["items"]; ok {
					if err := json.Unmarshal(raw, &items); err != nil {
						t.Fatal(err)
					}
				}
				for _, obj := range append([]map[string]json.RawMessage{s}, items...) {
					for k := range obj {
						if strings.HasPrefix(k, "x-") {
							t.Errorf("section %s has the key %s", s["id"], k)
						}
					}
				}
				for _, it := range items {
					for _, k := range []string{"refs", "covers", "suggested", "by", "items"} {
						if _, ok := it[k]; ok {
							t.Errorf("item %s has %s", it["id"], k)
						}
					}
				}
			}
		})
	}
}

// The text of Requirements before its first ### heading is the section's,
// and each ### heading outside a fenced block is an item titled with it,
// whose text is everything under it to the next ### or ## heading, deeper
// headings included: an area is never split.
func TestImport_ReadsEachRequirementAreaAsAnItem(t *testing.T) {
	t.Run("the requirements of a PRD of the repository", func(t *testing.T) {
		path := filepath.Join("..", "docs", "prd", "10-keep-a-prd-as-a-document-of-addressable-pieces.md")
		md, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s := sectionOf(t, imported(t, string(md), path), "requirements")
		if !strings.HasPrefix(s.Text, "A new command, `specp`,") {
			t.Errorf("the section's text opens %q", s.Text)
		}
		lines := strings.Split(string(md), "\n")
		var want []piece
		for i, line := range lines {
			if title, ok := strings.CutPrefix(line, "### "); ok {
				want = append(want, piece{title: title, text: lines[i+2]})
			}
		}
		var got []piece
		for _, it := range s.Items {
			first, _, _ := strings.Cut(it.Text, "\n")
			got = append(got, piece{title: it.Title, text: first})
		}
		if len(want) != 6 || want[0].title != "The document" || want[3].title != "Import" || !slices.Equal(got, want) {
			t.Errorf("areas %q; want the six of the file, %q", got, want)
		}
	})
	for _, tc := range []struct {
		name, body, text string
		items            []piece
	}{
		{"an area with a deeper heading", "### An area\n\nIts text.\n\n#### A detail\n\nMore.", "",
			[]piece{{title: "An area", text: "Its text.\n\n#### A detail\n\nMore."}}},
		{"an area with lists and a fenced block", "Before.\n\n### An area\n\n- one\n- two\n\n```\n### not an area\n```\n\n1. three",
			"Before.", []piece{{title: "An area", text: "- one\n- two\n\n```\n### not an area\n```\n\n1. three"}}},
		{"two areas", "### One\n\nThe first.\n\n### Two\n\nThe second.", "",
			[]piece{{title: "One", text: "The first."}, {title: "Two", text: "The second."}}},
		{"no area at all", "Only text,\n\nin two paragraphs.", "Only text,\n\nin two paragraphs.", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Requirements\n\n"+tc.body+"\n\n## Goals\n\n- A goal.\n", "10-t.md")
			s := sectionOf(t, doc, "requirements")
			if s.Text != tc.text {
				t.Errorf("text %q; want %q", s.Text, tc.text)
			}
			if got := pieces(s.Items); !slices.Equal(got, append([]piece{}, tc.items...)) {
				t.Errorf("items %+v; want %+v", got, tc.items)
			}
		})
	}
}

// A requirement area headed "Flow: " and a title is a flow, titled without
// the prefix; any other heading is an untagged area.
func TestImport_TagsAFlowArea(t *testing.T) {
	for _, tc := range []struct{ heading, title, tag string }{
		{"Flow: A person pushes with afc", "A person pushes with afc", "flow"},
		{"Flowers", "Flowers", ""},
		{"Flow:", "Flow:", ""},
	} {
		t.Run(tc.heading, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Requirements\n\n### "+tc.heading+"\n\nWhat happens.\n", "10-t.md")
			want := []piece{{title: tc.title, tag: tc.tag, text: "What happens."}}
			if got := pieces(sectionOf(t, doc, "requirements").Items); !slices.Equal(got, want) {
				t.Errorf("items %+v; want %+v", got, want)
			}
		})
	}
}

// The paragraphs that close the text of Requirements before its first area
// and begin "Constraint: " or "End-to-end flow: " are untitled items tagged
// constraint or flow, without the label, placed before the areas; one
// followed by an unlabelled paragraph, or inside an area, stays in its text.
func TestImport_MakesTheClosingConstraintsAndFlowsTaggedItems(t *testing.T) {
	area := piece{title: "An area", text: "What it does."}
	for _, tc := range []struct {
		name, body, text string
		items            []piece
	}{
		{"a constraint", "Some text.\n\nConstraint: Linux and macOS.\n\n### An area\n\nWhat it does.", "Some text.",
			[]piece{{tag: "constraint", text: "Linux and macOS."}, area}},
		{"a constraint and an end-to-end flow", "Some text.\n\nConstraint: Linux and macOS.\n\nEnd-to-end flow: a person\nimports a PRD.\n\n### An area\n\nWhat it does.",
			"Some text.", []piece{{tag: "constraint", text: "Linux and macOS."}, {tag: "flow", text: "a person\nimports a PRD."}, area}},
		{"a constraint followed by an unlabelled paragraph", "Some text.\n\nConstraint: Linux and macOS.\n\nMore text.\n\n### An area\n\nWhat it does.",
			"Some text.\n\nConstraint: Linux and macOS.\n\nMore text.", []piece{area}},
		{"a constraint inside an area", "Some text.\n\n### An area\n\nWhat it does.\n\nConstraint: Linux and macOS.", "Some text.",
			[]piece{{title: "An area", text: "What it does.\n\nConstraint: Linux and macOS."}}},
		{"a constraint whose text is a list, after its label", "Some text.\n\nConstraint:\n\n- Linux;\n- macOS.\n\n### An area\n\nWhat it does.",
			"Some text.", []piece{{tag: "constraint", text: "- Linux;\n- macOS."}, area}},
		{"a constraint and no area", "Some text.\n\nConstraint: Linux and macOS.", "Some text.",
			[]piece{{tag: "constraint", text: "Linux and macOS."}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Requirements\n\n"+tc.body+"\n", "10-t.md")
			s := sectionOf(t, doc, "requirements")
			if s.Text != tc.text {
				t.Errorf("text %q; want %q", s.Text, tc.text)
			}
			if got := pieces(s.Items); !slices.Equal(got, tc.items) {
				t.Errorf("items %+v; want %+v", got, tc.items)
			}
		})
	}
}

// Each numbered entry of Design Decisions is a decision: its bold question,
// its answer, the reason after "Why: ", and its state from a marker after
// the number or the question, else provisional where the entry holds the
// word, else settled.
func TestImport_ReadsEachNumberedDecision(t *testing.T) {
	body := `1. **One branch or several?** One. Why: A batch is a loop.
2. **Deadline?** (provisional) Two minutes.
3. **Events?** (open)
4. (provisional) Keep it.
5. The JSON is the source (the person).
6. Marked **provisional**: two minutes.
7. Improvisional naming stays.
8. **Which list?** This one:

   - first;
   - second.

   Why: Both are needed.
9. **Open with a block?** (open)

   ` + "```" + `
   Why: not a reason
   ` + "```"
	want := []piece{
		{title: "One branch or several?", text: "One.", reason: "A batch is a loop.", state: "settled"},
		{title: "Deadline?", text: "Two minutes.", state: "provisional"},
		{title: "Events?", state: "open"},
		{text: "Keep it.", state: "provisional"},
		{text: "The JSON is the source (the person).", state: "settled"},
		{text: "Marked **provisional**: two minutes.", state: "provisional"},
		{text: "Improvisional naming stays.", state: "settled"},
		{title: "Which list?", text: "This one:\n\n- first;\n- second.", reason: "Both are needed.", state: "settled"},
		{title: "Open with a block?", text: "```\nWhy: not a reason\n```", state: "open"},
	}
	doc := imported(t, "# T\n\n## Design Decisions\n\nWhat was decided.\n\n"+body+"\n", "10-t.md")
	s := sectionOf(t, doc, "decisions")
	if s.Text != "What was decided." {
		t.Errorf("text %q", s.Text)
	}
	got := pieces(s.Items)
	if len(got) != len(want) {
		t.Fatalf("%d decisions; want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("decision %d: %+v; want %+v", i+1, got[i], want[i])
		}
	}
}

// An entry of Sequencing written "**name**: text" with a snake_case package
// name is a part: its id the name with hyphens, its text without the closing
// "After: names.", and after those names with hyphens. Any other entry is an
// item like an entry of any list.
func TestImport_ReadsThePartsOfASplit(t *testing.T) {
	split := Section{ID: "split", Kind: "split", Items: []Item{
		{ID: "forge-client-reads", Text: "The client and the read routes."},
		{ID: "forge-writes", Text: "The routes that write.", After: []string{"forge-client-reads"}},
		{ID: "forge-webhook-ingress", Text: "Webhooks, verified\nand queued.", After: []string{"forge-writes"}},
		{ID: "forge-upstream-targets", Text: "Two targets:\n\n- upstream;\n- origin.", After: []string{"forge-writes"}},
	}}
	md := Render(document(split), "10-name.prd.json")
	s := sectionOf(t, imported(t, md, "10-name.md"), "split")
	if len(s.Items) != len(split.Items) {
		t.Fatalf("%d parts; want %d:\n%s", len(s.Items), len(split.Items), md)
	}
	for i, want := range split.Items {
		got := s.Items[i]
		if got.ID != want.ID || got.Text != want.Text || !slices.Equal(got.After, want.After) || got.Title != "" || got.Covers != nil {
			t.Errorf("part %d: %+v; want %+v", i+1, got, want)
		}
	}

	doc := imported(t, "# T\n\n## Sequencing\n\n1. First the client, then the reads.\n2. **a_b**: Two names. After: c_d, e_f.\n", "10-t.md")
	items := sectionOf(t, doc, "split").Items
	if len(items) != 2 || items[0].ID != "first-the-client-then-the" || items[0].After != nil ||
		items[0].Text != "First the client, then the reads." {
		t.Errorf("the entry in another form: %+v", items)
	}
	if len(items) == 2 && (items[1].ID != "a-b" || items[1].Text != "Two names." || !slices.Equal(items[1].After, []string{"c-d", "e-f"})) {
		t.Errorf("the part after two: %+v", items[1])
	}
}

// Each ### heading of Verified External API is an item titled with it, its
// text what stands under it, and a closing "Status: **…**" line its state,
// left out of the text.
func TestImport_ReadsEachExternalPackage(t *testing.T) {
	block := "```go\nfunc Open(path string) (*Repo, error)\n```"
	for _, tc := range []struct {
		name, body, text string
		items            []piece
	}{
		{"verified", "### github.com/go-git/go-git/v5 v5.12.0\n\n" + block + "\n\nStatus: **verified**", "",
			[]piece{{title: "github.com/go-git/go-git/v5 v5.12.0", text: block, state: "verified"}}},
		{"unverified", "### github.com/go-git/go-git/v5\n\n" + block + "\n\nStatus: **unverified**", "",
			[]piece{{title: "github.com/go-git/go-git/v5", text: block, state: "unverified"}}},
		{"not found", "What was read.\n\n### github.com/go-git/go-git/v5\n\n" + block + "\n\nStatus: **NOT FOUND**", "What was read.",
			[]piece{{title: "github.com/go-git/go-git/v5", text: block, state: "not_found"}}},
		{"no status line", "### github.com/go-git/go-git/v5\n\n" + block, "",
			[]piece{{title: "github.com/go-git/go-git/v5", text: block}}},
		{"no ### heading", "- `go-git`: `Open`.\n\nStatus: **verified**", "- `go-git`: `Open`.\n\nStatus: **verified**", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := imported(t, "# T\n\n## Verified External API\n\n"+tc.body+"\n", "10-t.md")
			s := sectionOf(t, doc, "external-api")
			if s.Text != tc.text {
				t.Errorf("text %q; want %q", s.Text, tc.text)
			}
			if got := pieces(s.Items); !slices.Equal(got, append([]piece{}, tc.items...)) {
				t.Errorf("items %+v; want %+v", got, tc.items)
			}
		})
	}
}

// Every id in the document is unique: the second and later use of a slug,
// a section's or an item's, in document order, gets -2, -3 and so on.
func TestImport_MakesEveryIDUniqueInDocumentOrder(t *testing.T) {
	md := `# T

## Goals

- Ship the importer for every PRD, first.
- Ship the importer for every PRD, again.
- Ship the importer for every PRD, last.

## Goals

- Another goal.

## Background

Some context.

## Requirements

### Background

An area.
`
	doc := imported(t, md, "10-t.md")
	var goals []string
	for _, it := range sectionOf(t, doc, "goals").Items {
		goals = append(goals, it.ID)
	}
	if want := []string{"ship-the-importer-for-every", "ship-the-importer-for-every-2", "ship-the-importer-for-every-3"}; !slices.Equal(goals, want) {
		t.Errorf("goal ids %v; want %v", goals, want)
	}
	if custom := sectionOf(t, doc, "goals-2"); custom.Kind != "custom" || custom.Title != "Goals" {
		t.Errorf("goals-2 is %+v", custom)
	}
	if areas := sectionOf(t, doc, "requirements").Items; len(areas) != 1 || areas[0].ID != "background-2" {
		t.Errorf("areas %+v; want one, background-2", areas)
	}
	seen := map[string]bool{}
	for _, s := range doc.Sections {
		ids := []string{s.ID}
		for _, it := range s.Items {
			ids = append(ids, it.ID)
		}
		for _, id := range ids {
			if seen[id] {
				t.Errorf("the id %s occurs twice", id)
			}
			seen[id] = true
		}
	}
}

// headingsOutsideFences are the lines of md that start with one to three #
// and a space, outside fenced blocks, as they are written.
func headingsOutsideFences(md string) []string {
	var out []string
	fence := ""
	for line := range strings.SplitSeq(md, "\n") {
		bare := strings.TrimLeft(line, " \t")
		switch {
		case fence != "":
			if strings.HasPrefix(bare, fence) && strings.TrimSpace(strings.TrimLeft(bare, fence[:1])) == "" {
				fence = ""
			}
		case strings.HasPrefix(bare, "```") || strings.HasPrefix(bare, "~~~"):
			fence = bare[:len(bare)-len(strings.TrimLeft(bare, bare[:1]))]
		case strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### "):
			out = append(out, line)
		}
	}
	return out
}

// Every Markdown PRD of the repository imports into a document that
// validates, and its render has the file's title, section and area
// headings, in the file's order.
func TestImport_KeepsTheHeadingsOfEveryPRDOfTheRepository(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "docs", "prd", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 9 {
		t.Fatalf("%d Markdown PRDs under docs/prd; want at least nine: %v", len(files), files)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			md, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			doc := imported(t, string(md), f)
			name := strings.TrimSuffix(filepath.Base(f), ".md") + ".prd.json"
			want := headingsOutsideFences(string(md))
			if got := headingsOutsideFences(Render(doc, name)); !slices.Equal(got, want) {
				t.Errorf("the render's headings\n%q\nwant the file's\n%q", got, want)
			}
		})
	}
}

// withoutNestedItems is doc with the items of its items removed.
func withoutNestedItems(doc *Document) *Document {
	for i := range doc.Sections {
		for j := range doc.Sections[i].Items {
			doc.Sections[i].Items[j].Items = nil
		}
	}
	return doc
}

// firstDifference is the line where a and b first differ, with its number,
// for a failure message.
func firstDifference(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range max(len(al), len(bl)) {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y || i >= len(al) || i >= len(bl) {
			return fmt.Sprintf("line %d: %q, then %q", i+1, x, y)
		}
	}
	return "none"
}

// A document without nested items renders, and the render imported and
// rendered again gives the same bytes: over the example and documents
// generated from a fixed seed in every form an import reads.
func TestImport_GivesARenderBackByteForByte(t *testing.T) {
	type input struct {
		name string
		doc  *Document
	}
	inputs := []input{{"the example without nested items", withoutNestedItems(exampleDoc(t))}}
	g := newGenerator(2026)
	for n := range 300 {
		inputs = append(inputs, input{fmt.Sprintf("generated %03d", n), g.document()})
	}
	for _, in := range inputs {
		t.Run(in.name, func(t *testing.T) {
			validates(t, in.doc)
			r1 := Render(in.doc, "10-name.prd.json")
			r2 := Render(imported(t, r1, "10-name.md"), "10-name.prd.json")
			if r1 != r2 {
				t.Errorf("the render does not come back; first difference at %s\nrender:\n%s\nagain:\n%s", firstDifference(r1, r2), r1, r2)
			}
		})
	}
}
