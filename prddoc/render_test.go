package prddoc

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
			Items: []Item{{ID: "an-item", Text: "The item of " + k.kind + "."}},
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
		"a leading newline and CRLF line ends":        "\nKeep the PRD as a document.\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			doc := document(
				Section{ID: "intent", Kind: "intent", Text: text},
				Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "one", Text: "A goal."}}},
			)
			md := Render(doc, "10-name.prd.json")
			_, rest, ok := strings.Cut(md, "## Intent\n\n")
			got, _, ok2 := strings.Cut(rest, "\n\n## ")
			if want := strings.TrimRight(text, "\r\n"); !ok || !ok2 || got != want {
				t.Fatalf("the intent is\n%q\nwant\n%q\nin\n%s", got, want, md)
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
// of their optional members, and gives some texts but the intent's leading
// and CRLF trailing empty lines, keeping the document valid.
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
		if s.Kind != "intent" && s.Text != "" && r.IntN(4) == 0 {
			s.Text = "\n" + s.Text + "\r\n\r\n"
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
		if it.Text != "" && r.IntN(4) == 0 {
			it.Text = "\n" + it.Text + "\r\n\r\n"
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
		title    string // the document's title; "" for "A document"
		sections []Section
		want     []string
	}{
		"titled": {
			"",
			[]Section{{ID: "documentation", Kind: "custom", Title: "Documentation", Text: "Which docs change."}},
			[]string{"# A document", "## Documentation"},
		},
		"untitled": {
			"",
			[]Section{{ID: "what-is-given-up", Kind: "custom", Text: "What is given up."}},
			[]string{"# A document", "## what-is-given-up"},
		},
		"two of them": {
			"",
			[]Section{
				{ID: "rollout", Kind: "custom", Title: "Rollout"},
				{ID: "what-is-given-up", Kind: "custom", Items: []Item{{ID: "speed", Text: "Speed."}}},
			},
			[]string{"# A document", "## Rollout", "## what-is-given-up"},
		},
		"a document title and a section title with line breaks": {
			"Push a branch\r\n  to the forge",
			[]Section{{ID: "rollout", Kind: "custom", Title: "Roll\n\nout", Text: "Later."}},
			[]string{"# Push a branch to the forge", "## Roll out"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc := document(tc.sections...)
			if tc.title != "" {
				doc.Title = tc.title
			}
			md := Render(doc, "10-name.prd.json")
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

// sectionBody is what md holds under its one section's heading, less the
// render's final newline.
func sectionBody(t *testing.T, md, heading string) string {
	t.Helper()
	_, body, ok := strings.Cut(md, "\n## "+heading+"\n\n")
	if !ok {
		t.Fatalf("no %q section with a body in\n%s", heading, md)
	}
	return strings.TrimSuffix(body, "\n")
}

// assertBody fails unless the body of the section under heading is the lines
// of want.
func assertBody(t *testing.T, md, heading string, want []string) {
	t.Helper()
	if got := sectionBody(t, md, heading); got != strings.Join(want, "\n") {
		t.Errorf("the %s section is\n%s\nwant\n%s", heading, got, strings.Join(want, "\n"))
	}
}

// listEntryCases are the items of a list section and the lines each renders
// to: want under every list kind, glossary under the glossary.
var listEntryCases = []struct {
	name     string
	items    []Item
	want     []string
	glossary []string
}{
	{
		name:     "title and text",
		items:    []Item{{ID: "a", Title: "Fast-forward", Text: "The push is fast-forward only."}},
		want:     []string{"- **Fast-forward.** The push is fast-forward only."},
		glossary: []string{"- **Fast-forward**: The push is fast-forward only."},
	},
	{
		name:     "title only",
		items:    []Item{{ID: "a", Title: "Automatic mirroring"}},
		want:     []string{"- **Automatic mirroring**"},
		glossary: []string{"- **Automatic mirroring**"},
	},
	{
		name:     "text only",
		items:    []Item{{ID: "a", Text: "A person can do it from `afc`."}},
		want:     []string{"- A person can do it from `afc`."},
		glossary: []string{"- A person can do it from `afc`."},
	},
	{
		name:     "a title ending in a question mark",
		items:    []Item{{ID: "a", Title: "Why not?", Text: "It would make hub a proxy."}},
		want:     []string{"- **Why not?** It would make hub a proxy."},
		glossary: []string{"- **Why not?**: It would make hub a proxy."},
	},
	{
		name: "titles ending in a full stop, an exclamation mark and a colon",
		items: []Item{
			{ID: "a", Title: "Pull requests.", Text: "Hub PRD 02."},
			{ID: "b", Title: "Never force!", Text: "Unless asked."},
			{ID: "c", Title: "Note:", Text: "The forge decides."},
		},
		want: []string{
			"- **Pull requests.** Hub PRD 02.",
			"- **Never force!** Unless asked.",
			"- **Note:** The forge decides.",
		},
		glossary: []string{
			"- **Pull requests.**: Hub PRD 02.",
			"- **Never force!**: Unless asked.",
			"- **Note:**: The forge decides.",
		},
	},
	{
		name:  "a text of two paragraphs",
		items: []Item{{ID: "a", Title: "Mirroring", Text: "It would make hub a proxy,\nand change what a push means.\n\nA later PRD may add it.\n"}},
		want: []string{
			"- **Mirroring.** It would make hub a proxy,",
			"  and change what a push means.",
			"",
			"  A later PRD may add it.",
		},
		glossary: []string{
			"- **Mirroring**: It would make hub a proxy,",
			"  and change what a push means.",
			"",
			"  A later PRD may add it.",
		},
	},
	{
		name:  "a text with a fenced block",
		items: []Item{{ID: "a", Title: "The CLI", Text: "One command:\n\n```sh\nafc workspace push <slug> <branch>\n```"}},
		want: []string{
			"- **The CLI.** One command:",
			"",
			"  ```sh",
			"  afc workspace push <slug> <branch>",
			"  ```",
		},
		glossary: []string{
			"- **The CLI**: One command:",
			"",
			"  ```sh",
			"  afc workspace push <slug> <branch>",
			"  ```",
		},
	},
	{
		name:  "a text that opens with a list",
		items: []Item{{ID: "a", Title: "Refused", Text: "- an integration branch;\n- a patch branch."}},
		want: []string{
			"- **Refused.**",
			"",
			"  - an integration branch;",
			"  - a patch branch.",
		},
		glossary: []string{
			"- **Refused**:",
			"",
			"  - an integration branch;",
			"  - a patch branch.",
		},
	},
	{
		name:     "an empty text",
		items:    []Item{{ID: "a", Text: ""}, {ID: "b", Text: "\n\n", Items: []Item{{ID: "c", Text: ""}}}},
		want:     []string{"-", "-", "  -"},
		glossary: []string{"-", "-", "  -"},
	},
	{
		name: "texts with leading empty lines and CRLF line ends",
		items: []Item{
			{ID: "a", Title: "Mirroring", Text: "\n\nIt would make hub a proxy.\r\n\r\n"},
			{ID: "b", Text: "\r\n  \nA later PRD may add it.\r\n"},
		},
		want:     []string{"- **Mirroring.** It would make hub a proxy.", "- A later PRD may add it."},
		glossary: []string{"- **Mirroring**: It would make hub a proxy.", "- A later PRD may add it."},
	},
	{
		name:     "a title with line breaks",
		items:    []Item{{ID: "a", Title: "Fast-\n  forward\r\nonly", Text: "The push."}},
		want:     []string{"- **Fast- forward only.** The push."},
		glossary: []string{"- **Fast- forward only**: The push."},
	},
	{
		name: "an item with two nested items",
		items: []Item{
			{ID: "a", Title: "Credentials", Text: "Resolved as the archive resolves them.", Items: []Item{
				{ID: "b", Text: "`GIT_PAT` first."},
				{ID: "c", Title: "Else", Text: "a username and a password."},
			}},
			{ID: "d", Text: "The next entry."},
		},
		want: []string{
			"- **Credentials.** Resolved as the archive resolves them.",
			"  - `GIT_PAT` first.",
			"  - **Else.** a username and a password.",
			"- The next entry.",
		},
		glossary: []string{
			"- **Credentials**: Resolved as the archive resolves them.",
			"  - `GIT_PAT` first.",
			"  - **Else**: a username and a password.",
			"- The next entry.",
		},
	},
}

// An item of a list section is a list entry: its bold title closed by a full
// stop, unless the title ends in a punctuation mark of its own, then its text,
// the lines after the first and its nested items indented two spaces under
// it. A term of the glossary keeps a colon after its bold title instead.
func TestRender_WritesEachItemOfAListSectionAsAListEntry(t *testing.T) {
	kinds := []struct{ kind, title, heading string }{
		{"goals", "", "Goals"},
		{"non_goals", "", "Non-goals"},
		{"background", "", "Background"},
		{"dependencies", "", "Dependencies"},
		{"custom", "Notes", "Notes"},
		{"glossary", "", "Glossary"},
	}
	for _, tc := range listEntryCases {
		for _, k := range kinds {
			t.Run(k.kind+"/"+tc.name, func(t *testing.T) {
				md := Render(document(Section{ID: "s", Kind: k.kind, Title: k.title, Items: tc.items}), "10-name.prd.json")
				want := tc.want
				if k.kind == "glossary" {
					want = tc.glossary
				}
				assertBody(t, md, k.heading, want)
			})
		}
	}
}

// A requirement item with a title is an area: its title as a heading, its
// text, then each nested item as a paragraph led by its bold title. One
// without a title is its text as a paragraph.
func TestRender_WritesARequirementAreaAsAHeadingAndItsPiecesAsParagraphs(t *testing.T) {
	for name, tc := range map[string]struct {
		items []Item
		want  []string
	}{
		"an area with a title and a text": {
			[]Item{{ID: "a", Title: "The operation", Text: "Hub pushes one branch to `origin`."}},
			[]string{"### The operation", "", "Hub pushes one branch to `origin`."},
		},
		"an area with three nested items, one of them untitled": {
			[]Item{{ID: "a", Title: "The branch", Text: "What is pushed.", Items: []Item{
				{ID: "b", Title: "The name", Text: "A ref in the trunk."},
				{ID: "c", Text: "The name is taken as given."},
				{ID: "d", Title: "Refused?", Text: "Before anything is sent."},
			}}},
			[]string{
				"### The branch",
				"",
				"What is pushed.",
				"",
				"**The name.** A ref in the trunk.",
				"",
				"The name is taken as given.",
				"",
				"**Refused?** Before anything is sent.",
			},
		},
		"an area with a fenced block in its text and nested items": {
			[]Item{{ID: "a", Title: "The route", Text: "One request:\n\n```\nPOST /api/v1/workspaces/:slug/branches/:name/push\n```", Items: []Item{
				{ID: "b", Title: "Authentication", Text: "An API key or a PAT."},
				{ID: "c", Title: "The lock", Text: "Taken for the push,\nreleased after."},
			}}},
			[]string{
				"### The route",
				"",
				"One request:",
				"",
				"```",
				"POST /api/v1/workspaces/:slug/branches/:name/push",
				"```",
				"",
				"**Authentication.** An API key or a PAT.",
				"",
				"**The lock.** Taken for the push,",
				"released after.",
			},
		},
		"a nested item whose text opens with a list": {
			[]Item{{ID: "a", Title: "The branch", Items: []Item{
				{ID: "b", Title: "Refused before anything is sent", Text: "- an integration branch: 400;\n- a patch branch: 400."},
			}}},
			[]string{
				"### The branch",
				"",
				"**Refused before anything is sent.**",
				"",
				"- an integration branch: 400;",
				"- a patch branch: 400.",
			},
		},
		"an area and a nested item whose titles hold line breaks": {
			[]Item{{ID: "a", Title: "The\nbranch", Items: []Item{
				{ID: "b", Title: "The\r\n\r\nname", Text: "A ref."},
			}}},
			[]string{"### The branch", "", "**The name.** A ref."},
		},
		"a top-level item with a text and no title": {
			[]Item{{ID: "a", Text: "Hub keeps the lock for the push."}},
			[]string{"Hub keeps the lock for the push."},
		},
		"areas and paragraphs in the document's order": {
			[]Item{
				{ID: "a", Title: "The CLI", Text: "`afc workspace push`."},
				{ID: "b", Text: "One JSON document."},
				{ID: "c", Title: "The audit"},
			},
			[]string{"### The CLI", "", "`afc workspace push`.", "", "One JSON document.", "", "### The audit"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			md := Render(document(Section{ID: "requirements", Kind: "requirements", Items: tc.items}), "10-name.prd.json")
			assertBody(t, md, "Requirements", tc.want)
		})
	}
}

// A requirement tagged flow or constraint carries its label, and an untagged
// one carries none.
func TestRender_LabelsTaggedRequirementItems(t *testing.T) {
	labels := []string{"### Flow: ", "End-to-end flow:", "Constraint:"}
	for name, tc := range map[string]struct {
		items []Item
		line  string // lines of the body, in a row
		label string // the one label the body holds, once; "" for none
	}{
		"an untitled constraint whose text opens with a list": {
			[]Item{{ID: "a", Tag: "constraint", Text: "- one\n- two"}},
			"Constraint:\n\n- one\n- two", "Constraint:",
		},
		"an untitled flow whose text opens with a fenced block": {
			[]Item{{ID: "a", Tag: "flow", Text: "```\nafc workspace push\n```"}},
			"End-to-end flow:\n\n```\nafc workspace push\n```", "End-to-end flow:",
		},
		"a nested titled constraint whose text opens with a list": {
			[]Item{{ID: "a", Title: "The operation", Items: []Item{{ID: "b", Title: "Refused", Tag: "constraint", Text: "- one\n- two"}}}},
			"Constraint: **Refused.**\n\n- one\n- two", "Constraint:",
		},
		"a top-level titled flow": {
			[]Item{{ID: "a", Title: "A person pushes with afc", Tag: "flow", Text: "It prints the response."}},
			"### Flow: A person pushes with afc", "### Flow: ",
		},
		"a top-level untitled flow": {
			[]Item{{ID: "a", Tag: "flow", Text: "A caller lands a branch on the forge."}},
			"End-to-end flow: A caller lands a branch on the forge.", "End-to-end flow:",
		},
		"a nested titled flow": {
			[]Item{{ID: "a", Title: "The operation", Items: []Item{{ID: "b", Title: "Landing", Tag: "flow", Text: "Push, then open a pull request."}}}},
			"End-to-end flow: **Landing.** Push, then open a pull request.", "End-to-end flow:",
		},
		"a nested titled constraint": {
			[]Item{{ID: "a", Title: "The operation", Items: []Item{{ID: "b", Title: "The push itself", Tag: "constraint", Text: "The archive's go-git push."}}}},
			"Constraint: **The push itself.** The archive's go-git push.", "Constraint:",
		},
		"a top-level untitled constraint": {
			[]Item{{ID: "a", Tag: "constraint", Text: "Linux and macOS"}},
			"Constraint: Linux and macOS", "Constraint:",
		},
		"a top-level titled constraint": {
			[]Item{{ID: "a", Title: "The platforms", Tag: "constraint", Text: "Linux and macOS."}},
			"### Constraint: The platforms", "Constraint:",
		},
		"untagged items": {
			[]Item{{ID: "a", Title: "The CLI", Text: "One command.", Items: []Item{{ID: "b", Title: "Exit codes", Text: "Those of apikit."}}}},
			"**Exit codes.** Those of apikit.", "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			md := Render(document(Section{ID: "requirements", Kind: "requirements", Items: tc.items}), "10-name.prd.json")
			body := sectionBody(t, md, "Requirements")
			if !strings.Contains("\n"+body+"\n", "\n"+tc.line+"\n") {
				t.Errorf("no lines %q in\n%s", tc.line, body)
			}
			for _, label := range labels {
				want := 0
				if label == tc.label {
					want = 1
				}
				if got := strings.Count(body, label); got != want {
					t.Errorf("%q appears %d times, want %d, in\n%s", label, got, want, body)
				}
			}
		})
	}
}

// Decisions are numbered from 1 in list order: the bold question, the marker
// of a provisional or open answer, the answer, and why where there is a
// reason.
func TestRender_NumbersTheDecisionsInListOrder(t *testing.T) {
	for name, tc := range map[string]struct {
		items []Item
		want  []string
	}{
		"settled with a reason": {
			[]Item{{ID: "a", Title: "One branch per request?", Text: "Yes.", State: "settled", Reason: "A batch is a loop."}},
			[]string{"1. **One branch per request?** Yes. Why: A batch is a loop."},
		},
		"provisional with a reason": {
			[]Item{{ID: "a", Title: "Fast-forward only?", Text: "Yes, until the caller says force.", State: "provisional", Reason: "A service holds the credential."}},
			[]string{"1. **Fast-forward only?** (provisional) Yes, until the caller says force. Why: A service holds the credential."},
		},
		"open with a suggested answer and no reason": {
			[]Item{{ID: "a", Title: "How long may the push take?", Text: "Suggested: two minutes.", State: "open", Suggested: true}},
			[]string{"1. **How long may the push take?** (open) Suggested: two minutes."},
		},
		"open with a question alone": {
			[]Item{{ID: "a", Title: "Is the event emitted for a refused push?", State: "open"}},
			[]string{"1. **Is the event emitted for a refused push?** (open)"},
		},
		"settled with no state member": {
			[]Item{{ID: "a", Title: "Forward to upstream?", Text: "No.", Reason: "It would change what a push means."}},
			[]string{"1. **Forward to upstream?** No. Why: It would change what a push means."},
		},
		"provisional with a text and no title": {
			[]Item{{ID: "a", Text: "Push one named branch.", State: "provisional"}},
			[]string{"1. (provisional) Push one named branch."},
		},
		"a text of two lines": {
			[]Item{{ID: "a", Title: "Who may push?", Text: "The owner,\nor a credential with write.", Reason: "As for sync."}},
			[]string{"1. **Who may push?** The owner,", "   or a credential with write. Why: As for sync."},
		},
		"three decisions": {
			[]Item{
				{ID: "c", Title: "First?", Text: "One."},
				{ID: "a", Title: "Second?", Text: "Two.", State: "open"},
				{ID: "b", Title: "Third?", Text: "Three.", Reason: "Last."},
			},
			[]string{"1. **First?** One.", "2. **Second?** (open) Two.", "3. **Third?** Three. Why: Last."},
		},
		"a fenced text with a reason": {
			[]Item{{ID: "a", Title: "Q", Text: "```\ncode\n```", Reason: "r"}},
			[]string{"1. **Q**", "", "   ```", "   code", "   ```", "", "   Why: r"},
		},
		"a text ending in a list with a reason": {
			[]Item{{ID: "a", Title: "Q", Text: "a\n- l1\n- l2", Reason: "r2"}},
			[]string{"1. **Q** a", "   - l1", "   - l2", "", "   Why: r2"},
		},
		"a text ending in a list item's continuation, a table and a quote": {
			[]Item{
				{ID: "a", Title: "Q", Text: "a\n\n1. one\n   more", Reason: "r"},
				{ID: "b", Text: "| a |\n|---|\n| 1 |", Reason: "r"},
				{ID: "c", Text: "> quoted", Reason: "r"},
			},
			[]string{
				"1. **Q** a", "", "   1. one", "      more", "", "   Why: r",
				"2. | a |", "   |---|", "   | 1 |", "", "   Why: r",
				"3. > quoted", "", "   Why: r",
			},
		},
		"a text ending in a paragraph after a list, with a reason": {
			[]Item{{ID: "a", Title: "Q", Text: "- l1\n\nAfter.", Reason: "r"}},
			[]string{"1. **Q**", "", "   - l1", "", "   After. Why: r"},
		},
		"an untitled decision with an empty text": {
			[]Item{{ID: "a", Title: "First?", Text: "One."}, {ID: "b", Text: "\n"}, {ID: "c", Text: ""}},
			[]string{"1. **First?** One.", "2.", "3."},
		},
		"a question with a line break": {
			[]Item{{ID: "a", Title: "Fast-forward\nonly?", Text: "Yes.", State: "open"}},
			[]string{"1. **Fast-forward only?** (open) Yes."},
		},
	} {
		t.Run(name, func(t *testing.T) {
			md := Render(document(Section{ID: "decisions", Kind: "decisions", Items: tc.items}), "10-name.prd.json")
			assertBody(t, md, "Design Decisions", tc.want)
		})
	}
}

// The parts of a split are numbered from 1 in list order under their package
// names, the part's id with its hyphens made underscores, each followed by
// the parts it builds on.
func TestRender_NumbersThePartsOfASplitUnderTheirPackageNames(t *testing.T) {
	for name, tc := range map[string]struct {
		items []Item
		want  []string
	}{
		"the four parts of the forge": {
			[]Item{
				{ID: "forge-client-reads", Text: "The client and the reads.", Covers: []string{"forge-client"}},
				{ID: "forge-writes", Text: "Issues, comments and pull requests.", After: []string{"forge-client-reads"}},
				{ID: "forge-webhook-ingress", Text: "The ingress and the delivery log.", After: []string{"forge-writes"}},
				{ID: "forge-upstream-targets", Text: "`?target=upstream` on carry-patch workspaces.", After: []string{"forge-writes"}, Suggested: true},
			},
			[]string{
				"1. **forge_client_reads**: The client and the reads.",
				"2. **forge_writes**: Issues, comments and pull requests. After: forge_client_reads.",
				"3. **forge_webhook_ingress**: The ingress and the delivery log. After: forge_writes.",
				"4. **forge_upstream_targets**: `?target=upstream` on carry-patch workspaces. After: forge_writes.",
			},
		},
		"a part after two parts": {
			[]Item{{ID: "e-f", Text: "Both of them.", After: []string{"a-b", "c-d"}}},
			[]string{"1. **e_f**: Both of them. After: a_b, c_d."},
		},
		"a part whose text is a list, after a part": {
			[]Item{{ID: "p", Text: "- x\n- y", After: []string{"q"}}},
			[]string{"1. **p**:", "", "   - x", "   - y", "", "   After: q."},
		},
		"a part whose text ends in a fenced block, after a part": {
			[]Item{{ID: "p", Text: "Run:\n\n~~~\nmake\n~~~\n", After: []string{"q-r"}}},
			[]string{"1. **p**: Run:", "", "   ~~~", "   make", "   ~~~", "", "   After: q_r."},
		},
	} {
		t.Run(name, func(t *testing.T) {
			md := Render(document(Section{ID: "split", Kind: "split", Items: tc.items}), "10-name.prd.json")
			assertBody(t, md, "Sequencing", tc.want)
		})
	}
}

// An external package is its name as a heading, the signatures read, and the
// status of that reading where the item has one.
func TestRender_WritesAnExternalPackageAsAHeadingItsTextAndItsStatus(t *testing.T) {
	text := "Read with `go doc`:\n\n```go\nfunc NewCompiler() *Compiler\n```"
	signatures := []string{"### github.com/santhosh-tekuri/jsonschema/v6 v6.0.3", "", "Read with `go doc`:", "", "```go", "func NewCompiler() *Compiler", "```"}
	for _, tc := range []struct {
		state  string
		status []string
	}{
		{"verified", []string{"", "Status: **verified**"}},
		{"unverified", []string{"", "Status: **unverified**"}},
		{"not_found", []string{"", "Status: **NOT FOUND**"}},
		{"", nil},
	} {
		t.Run("state "+tc.state, func(t *testing.T) {
			item := Item{ID: "jsonschema", Title: "github.com/santhosh-tekuri/jsonschema/v6 v6.0.3", Text: text, State: tc.state}
			md := Render(document(Section{ID: "external-api", Kind: "external_api", Items: []Item{item}}), "10-name.prd.json")
			assertBody(t, md, "Verified External API", append(slices.Clone(signatures), tc.status...))
		})
	}
}

// The Markdown checked in beside the example document is that document's
// render, byte for byte, so the example stays a true picture of the render.
func TestRender_MatchesTheExampleRenderCheckedInBesideIt(t *testing.T) {
	const name = "05-push-a-workspace-branch-to-the-forge"
	dir := filepath.Join("..", "specification", "examples")
	doc, err := Load(filepath.Join(dir, name+".prd.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(dir, name+".md"))
	if err != nil {
		t.Fatal(err)
	}
	got := Render(doc, name+".prd.json")
	if got == string(want) {
		return
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	line := 0
	for line < min(len(gotLines), len(wantLines)) && gotLines[line] == wantLines[line] {
		line++
	}
	at := func(lines []string) string {
		if line < len(lines) {
			return lines[line]
		}
		return "(end of file)"
	}
	t.Errorf("specification/examples/%s.md is not the render of its document; run "+
		"specp specification/examples/%s.prd.json --render and commit the result.\n"+
		"first difference at line %d:\nrender: %q\nfile:   %q", name, name, line+1, at(gotLines), at(wantLines))
}
