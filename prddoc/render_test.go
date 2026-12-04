package prddoc

import (
	"encoding/json"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
)

// document is a document titled "A document" holding sections.
func document(sections ...Section) *Document {
	return &Document{SchemaVersion: 1, Title: "A document", Sections: sections}
}

// headingLines are the lines of md that are a title or a section heading.
func headingLines(md string) []string {
	var out []string
	for line := range strings.SplitSeq(md, "\n") {
		if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") {
			out = append(out, line)
		}
	}
	return out
}

// twoEmptyLines reports the line number of the second of two empty lines in
// a row outside a fenced block, or 0 when md holds none.
func twoEmptyLines(md string) int {
	fenced, empty := false, 0
	for i, line := range strings.Split(strings.TrimSuffix(md, "\n"), "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " "), "```") {
			fenced, empty = !fenced, 0
			continue
		}
		if fenced || line != "" {
			empty = 0
			continue
		}
		if empty++; empty == 2 {
			return i + 1
		}
	}
	return 0
}

// The render opens with the comment naming the document, then the title, then
// one heading per section in the document's order, each section's text before
// its items.
func TestRender_HeadsEachSectionByItsKindInTheDocumentsOrder(t *testing.T) {
	kinds := []struct{ kind, heading string }{
		{"decisions", "Design Decisions"},
		{"glossary", "Glossary"},
		{"intent", "Intent"},
		{"split", "Sequencing"},
		{"background", "Background"},
		{"external_api", "Verified External API"},
		{"goals", "Goals"},
		{"dependencies", "Dependencies"},
		{"non_goals", "Non-goals"},
		{"requirements", "Requirements"},
	}
	doc := document()
	want := []string{"# A document"}
	for _, k := range kinds {
		doc.Sections = append(doc.Sections, Section{
			ID: strings.ReplaceAll(k.kind, "_", "-"), Kind: k.kind,
			Text:  "The text of " + k.kind + ".",
			Items: []Item{{ID: "an-item", Title: "The item of " + k.kind}},
		})
		want = append(want, "## "+k.heading)
	}
	md := Render(doc, "10-name.prd.json")

	first, _, _ := strings.Cut(md, "\n")
	if comment := "<!-- Generated from 10-name.prd.json. Do not edit: change that file, or run specp 10-name.prd.json --render. -->"; first != comment {
		t.Errorf("line 1 is %q, want %q", first, comment)
	}
	if got := headingLines(md); !reflect.DeepEqual(got, want) {
		t.Errorf("headings\n%q\nwant\n%q\nin\n%s", got, want, md)
	}
	for i, k := range kinds {
		heading := strings.Index(md, "\n## "+k.heading+"\n")
		text := strings.Index(md, "The text of "+k.kind+".")
		item := strings.Index(md, "The item of "+k.kind)
		next := len(md)
		if i+1 < len(kinds) {
			next = strings.Index(md, "\n## "+kinds[i+1].heading+"\n")
		}
		if heading < 0 || !(heading < text && text < item && item < next) {
			t.Errorf("the %s section is not its heading, its text, then its item: at %d, %d, %d before %d", k.kind, heading, text, item, next)
		}
	}
}

// The intent's text is the paragraph under its heading byte for byte: no
// trim, no wrap, no escape.
func TestRender_WritesTheIntentTextByteForByte(t *testing.T) {
	for name, text := range map[string]string{
		"one line":       "Keep the PRD as a document.",
		"two paragraphs": "A PRD is written in turns,\nand a file gives them nothing to hold on to.\n\nKeep it as a document.",
		"a fenced block, a table and trailing spaces": "Before.\n\n```go\nfunc f() {\n\n\treturn\n}\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nA line with trailing spaces  \nand the line after it.",
		"markup characters":                           "Stars *a*, underscores _b_, a <tag> & an ampersand.",
	} {
		t.Run(name, func(t *testing.T) {
			doc := document(
				Section{ID: "intent", Kind: "intent", Text: text},
				Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "one", Text: "A goal."}}},
			)
			md := Render(doc, "10-name.prd.json")
			_, rest, ok := strings.Cut(md, "## Intent\n\n")
			got, _, ok2 := strings.Cut(rest, "\n\n## ")
			if !ok || !ok2 || got != text {
				t.Fatalf("the intent is\n%q\nwant\n%q\nin\n%s", got, text, md)
			}
			h1, err1 := afspec.ComputeIntentHash(md)
			h2, err2 := afspec.ComputeIntentHash(Render(doc, "10-name.prd.json"))
			if err1 != nil || err2 != nil || h1 != h2 {
				t.Errorf("intent hashes %q (%v) and %q (%v)", h1, err1, h2, err2)
			}
		})
	}
}

// vary shuffles the sections and items of doc and drops some of them and some
// of their optional members, keeping the document valid.
func vary(r *rand.Rand, doc *Document) {
	r.Shuffle(len(doc.Sections), func(i, j int) { doc.Sections[i], doc.Sections[j] = doc.Sections[j], doc.Sections[i] })
	var kept []Section
	for _, s := range doc.Sections {
		if r.IntN(10) == 0 {
			continue
		}
		if r.IntN(4) == 0 {
			s.Text = ""
		}
		if s.Kind == "custom" && r.IntN(3) == 0 {
			s.Title = ""
		}
		s.Items = varyItems(r, s.Items)
		kept = append(kept, s)
	}
	doc.Sections = kept
}

func varyItems(r *rand.Rand, items []Item) []Item {
	if r.IntN(5) == 0 {
		return nil
	}
	r.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	var kept []Item
	for _, it := range items {
		if r.IntN(8) == 0 {
			continue
		}
		if it.Title != "" && it.Text != "" && r.IntN(4) == 0 {
			if r.IntN(2) == 0 {
				it.Title = ""
			} else {
				it.Text = ""
			}
		}
		if r.IntN(3) == 0 {
			it.Refs = nil
		}
		if r.IntN(3) == 0 {
			it.Tag, it.State, it.Reason, it.By, it.Suggested = "", "", "", "", false
		}
		it.Items = varyItems(r, it.Items)
		kept = append(kept, it)
	}
	return kept
}

// Over the example and documents varied from it, a document and its reloaded
// copy render to the same bytes, which end in one newline and hold no two
// empty lines in a row outside a fenced block.
func TestRender_GivesTheSameBytesForTheSameDocument(t *testing.T) {
	example, err := Load(filepath.Join("..", "specification", "examples", "05-push-a-workspace-branch-to-the-forge.prd.json"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := json.Marshal(example)
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(32, 2))
	for n := range 200 {
		var doc Document
		if err := json.Unmarshal(base, &doc); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			vary(r, &doc)
		}
		data, err := json.Marshal(&doc)
		if err != nil {
			t.Fatal(err)
		}
		reloaded, err := Load(write(t, string(data)))
		if err != nil {
			t.Fatalf("document %d does not reload: %v", n, err)
		}
		a := Render(&doc, "05-push.prd.json")
		b := Render(reloaded, "05-push.prd.json")
		if a != b {
			t.Fatalf("document %d renders differently once reloaded:\n%s\n----\n%s", n, a, b)
		}
		if !strings.HasSuffix(a, "\n") || strings.HasSuffix(a, "\n\n") {
			t.Fatalf("document %d does not end in exactly one newline:\n%q", n, a)
		}
		if line := twoEmptyLines(a); line > 0 {
			t.Fatalf("document %d holds two empty lines in a row at line %d:\n%s", n, line, a)
		}
	}
}

// A custom section is headed by its title, or by its id where it has none.
func TestRender_HeadsACustomSectionByItsTitleOrItsID(t *testing.T) {
	for name, tc := range map[string]struct {
		sections []Section
		want     []string
	}{
		"titled": {
			[]Section{{ID: "documentation", Kind: "custom", Title: "Documentation", Text: "Which docs change."}},
			[]string{"# A document", "## Documentation"},
		},
		"untitled": {
			[]Section{{ID: "what-is-given-up", Kind: "custom", Text: "What is given up."}},
			[]string{"# A document", "## what-is-given-up"},
		},
		"two of them": {
			[]Section{
				{ID: "rollout", Kind: "custom", Title: "Rollout"},
				{ID: "what-is-given-up", Kind: "custom", Items: []Item{{ID: "speed", Text: "Speed."}}},
			},
			[]string{"# A document", "## Rollout", "## what-is-given-up"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			md := Render(document(tc.sections...), "10-name.prd.json")
			if got := headingLines(md); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("headings %q, want %q in\n%s", got, tc.want, md)
			}
		})
	}
}

// A section with neither text nor items is its heading, followed by the next
// heading or by the end of the render.
func TestRender_WritesAnEmptySectionAsItsHeadingAlone(t *testing.T) {
	goals := Section{ID: "goals", Kind: "goals"}
	nonGoals := Section{ID: "non-goals", Kind: "non_goals", Items: []Item{{ID: "no-app", Text: "No app."}}}

	md := Render(document(goals, nonGoals), "10-name.prd.json")
	if !strings.Contains(md, "\n## Goals\n\n## Non-goals\n") {
		t.Errorf("an empty section followed by another:\n%s", md)
	}
	md = Render(document(nonGoals, goals), "10-name.prd.json")
	if !strings.HasSuffix(md, "\n## Goals\n") {
		t.Errorf("an empty section at the end:\n%s", md)
	}
}

// Ids, suggested markers, refs and x- keys are data for tools, not for a
// reader: the render shows every title and text and none of them.
func TestRender_LeavesIDsSuggestedRefsAndExtensionKeysOut(t *testing.T) {
	ext := map[string]json.RawMessage{"x-zz": json.RawMessage(`"zz-ext"`)}
	refs := []Ref{{To: "file", Target: "zz/ref/target.go", Version: "zz-version", Note: "zz-note", Extensions: ext}}
	item := func(n, title, text string, nested ...Item) Item {
		return Item{ID: "zz-id-" + n, Title: title, Text: text, Suggested: true, Refs: refs, Extensions: ext, Items: nested}
	}
	doc := document(
		Section{ID: "zz-id-1", Kind: "goals", Text: "Goals text.", Extensions: ext, Items: []Item{
			item("2", "", "A goal."),
		}},
		Section{ID: "zz-id-3", Kind: "requirements", Extensions: ext, Items: []Item{
			item("4", "An area", "What the area does.", item("5", "A piece", "What the piece does.")),
		}},
		Section{ID: "zz-id-6", Kind: "decisions", Extensions: ext, Items: []Item{
			item("7", "A question?", "An answer."),
		}},
		Section{ID: "zz-id-8", Kind: "custom", Title: "Notes", Text: "Notes text.", Extensions: ext},
	)
	doc.Extensions = ext
	md := Render(doc, "10-name.prd.json")

	for _, shown := range []string{"Goals text.", "A goal.", "An area", "What the area does.", "A piece", "What the piece does.", "A question?", "An answer.", "Notes", "Notes text."} {
		if !strings.Contains(md, shown) {
			t.Errorf("the render does not show %q:\n%s", shown, md)
		}
	}
	for _, hidden := range []string{"zz-id-", "zz/ref/target.go", "zz-version", "zz-note", "zz-ext", "x-zz", "suggested"} {
		if strings.Contains(md, hidden) {
			t.Errorf("the render shows %q:\n%s", hidden, md)
		}
	}
}
