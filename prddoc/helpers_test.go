package prddoc

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repository builds a temporary repository for a check and returns the
// options of a check of a document at .specs/prd/10-doc.prd.json in it, with
// .specs as the spec root. Each key of files is a path, with slashes,
// relative to the repository: one that ends in a slash becomes a directory,
// any other a file that holds its value. A path may leave the repository
// through .., to put a file beside it.
func repository(t *testing.T, files map[string]string) CheckOptions {
	t.Helper()
	root := filepath.Join(t.TempDir(), "repo")
	opts := CheckOptions{
		File:     filepath.Join(root, ".specs", "prd", "10-doc.prd.json"),
		Root:     root,
		SpecsDir: filepath.Join(root, ".specs"),
	}
	if err := os.MkdirAll(filepath.Dir(opts.File), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return opts
}

// exampleDoc is the example document of the format, loaded where it is
// checked in.
func exampleDoc(t *testing.T) *Document {
	t.Helper()
	doc, err := Load(filepath.Join("..", "specification", "examples", "05-push-a-workspace-branch-to-the-forge.prd.json"))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// validates fails the test when doc does not validate against the schema,
// which only Load checks, from a file.
func validates(t *testing.T, doc *Document) {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(write(t, string(b))); err != nil {
		t.Fatalf("the document does not validate: %v\n%s", err, b)
	}
}

// generator makes valid documents from a fixed seed, in the forms an import
// reads back from their render: every section kind and custom sections;
// entries with a title and a text, or either alone, titles ending in a mark
// of their own; texts of several lines and paragraphs holding lists, tables,
// quotes and fenced blocks whose lines look like headings and list entries;
// tagged requirements before the areas, flow areas; decisions in the three
// states with and without a question and a reason; parts with the parts they
// come after; external packages in every state. It leaves out what a render
// cannot carry back (ADR 32): nested items; a text opening with a bold run, a
// list marker or a label, which reads as the entry's title or a tag; a title
// closed by a full stop, which the render adds itself; the word provisional
// in a settled decision; a part without text; an external package without a
// title; a custom section headed like a kind; and a list section's text that
// ends in a list, which reads as its items.
type generator struct {
	r *rand.Rand
	n int // the ids given so far
}

func newGenerator(seed uint64) *generator {
	return &generator{r: rand.New(rand.NewPCG(seed, seed))}
}

var (
	// leadWords open a sentence: plain words, so that a line never opens
	// with a marker.
	leadWords = []string{"the", "an", "every", "one", "import", "render", "author", "each", "nothing", "this"}
	// words are the rest of a sentence, Markdown marks and characters that
	// a render must not escape included.
	words = []string{"importer", "reads", "a", "heading", "list", "entry", "document", "section", "item",
		"writes", "file", "once", "every", "line", "text", "block", "command", "package", "branch", "forge",
		"push", "title", "schema", "`specp`", "`--force`", "<b>", "&", "*stars*", "_marks_", "it's",
		"(aside)", "x/y", "v1.2", "naïve", "50%", "#hash", "1.", "- dash", "**bold**", "a:b"}
	// titleWords make titles; none is a part's name.
	titleWords = []string{"keep", "the", "importer", "honest", "render", "every", "list", "`afc`", "forge", "once",
		"a", "heading", "branch", "document", "flow", "lock", "audit"}
	// customTitles head custom sections; none is a kind's heading.
	customTitles = []string{"Open questions", "Documentation", "Rollout plan", "Risks?", "What is given up",
		"Notes: on the API", "`afc` and the forge", "Glossary of terms"}
	// partNames name the parts of a split; no title, text or section makes
	// their slug.
	partNames = []string{"alpha-store", "bravo", "charlie-reads", "delta-v2", "echo-writes", "foxtrot-hooks", "golf"}
	// apiTitles head external packages.
	apiTitles = []string{"github.com/go-git/go-git/v5 v5.12.0", "golang.org/x/mod", "`net/http`", "github.com/alpha/bravo"}
	// fenceLines are what a fenced block holds: lines that would be headings,
	// list entries, labels, reasons and status lines outside it.
	fenceLines = []string{"# Not a title", "## Not a section", "### Not an area", "- not an entry",
		"1. not a decision", "**Not a title.** text", "Why: not a reason", "After: not_a_part.",
		"Constraint: not a constraint", "Status: **verified**", "    indented", "func Open(path string) (*Repo, error)", ""}
	listMarkers = []string{"- ", "* ", "+ "}
	titleMarks  = []string{"", "", "", "?", "!", ":"}
)

func (g *generator) pick(from []string) string { return from[g.r.IntN(len(from))] }

// chance is true one time in n.
func (g *generator) chance(n int) bool { return g.r.IntN(n) == 0 }

func (g *generator) id() string {
	g.n++
	return fmt.Sprintf("piece-%d", g.n)
}

// sentence is a capitalised sentence; with provisional it may hold that word.
func (g *generator) sentence(provisional bool) string {
	lead := g.pick(leadWords)
	out := []string{strings.ToUpper(lead[:1]) + lead[1:]}
	for range 2 + g.r.IntN(7) {
		out = append(out, g.pick(words))
	}
	if provisional && g.chance(3) {
		out = append(out, "provisional")
	}
	return strings.Join(out, " ") + g.pick([]string{".", ".", ".", "?", ";"})
}

// paragraph is one to three lines of sentences, a line sometimes closed by
// a hard break.
func (g *generator) paragraph(provisional bool) string {
	lines := make([]string, 1+g.r.IntN(3))
	for i := range lines {
		lines[i] = g.sentence(provisional)
		if g.chance(3) {
			lines[i] += " " + g.sentence(provisional)
		}
		if i+1 < len(lines) && g.chance(8) {
			lines[i] += "  "
		}
	}
	return strings.Join(lines, "\n")
}

// list is a list of two or three entries, bulleted or numbered, one of them
// sometimes with a nested entry.
func (g *generator) list(provisional bool) string {
	marker := g.pick(listMarkers)
	numbered := g.chance(3)
	var lines []string
	for i := range 2 + g.r.IntN(2) {
		if numbered {
			marker = fmt.Sprintf("%d. ", i+1)
		}
		lines = append(lines, marker+g.sentence(provisional))
		if g.chance(4) {
			lines = append(lines, strings.Repeat(" ", len(marker))+"- "+g.sentence(provisional))
		}
	}
	return strings.Join(lines, "\n")
}

// fenced is a fenced block of backticks or tildes holding lines that read as
// something else outside a fence.
func (g *generator) fenced() string {
	fence := strings.Repeat(g.pick([]string{"`", "~"}), 3+g.r.IntN(2))
	lines := []string{fence + g.pick([]string{"", "", "md", "go"})}
	for range 1 + g.r.IntN(4) {
		lines = append(lines, g.pick(fenceLines))
	}
	// A block's last line is never empty, so that what holds it ends where
	// its fence does.
	lines = append(lines, g.pick(fenceLines[:len(fenceLines)-1]), fence)
	return strings.Join(lines, "\n")
}

// block is a block other than a paragraph.
func (g *generator) block(provisional bool) string {
	switch g.r.IntN(5) {
	case 0, 1:
		return g.fenced()
	case 2:
		return g.list(provisional)
	case 3:
		return "| a | b |\n|---|---|\n| " + g.pick(words) + " | " + g.pick(words) + " |"
	default:
		return "> " + g.sentence(provisional)
	}
}

// textForm is how a text may open and close.
type textForm struct {
	blockFirst  bool // it may open with a block other than a paragraph
	listLast    bool // it may close with a list
	provisional bool // it may hold the word provisional
}

// text is one to three blocks, the first a paragraph unless the form lets
// it open with another block.
func (g *generator) text(f textForm) string {
	n := 1 + g.r.IntN(3)
	blocks := make([]string, n)
	for i := range blocks {
		switch {
		case i == 0 && !f.blockFirst, g.chance(2):
			blocks[i] = g.paragraph(f.provisional)
		default:
			blocks[i] = g.block(f.provisional)
			if i == n-1 && !f.listLast && listMarker.MatchString(blocks[i]) {
				blocks[i] = g.fenced()
			}
		}
	}
	return strings.Join(blocks, "\n\n")
}

// title is a title of one to four words, sometimes closed by ?, ! or :.
func (g *generator) title() string {
	out := make([]string, 1+g.r.IntN(4))
	for i := range out {
		out[i] = g.pick(titleWords)
	}
	t := strings.Join(out, " ")
	if t[0] >= 'a' && t[0] <= 'z' {
		t = strings.ToUpper(t[:1]) + t[1:]
	}
	return t + g.pick(titleMarks)
}

// entry is an item of a list section: a title and a text, a title alone, or
// a text alone, which opens with a paragraph so that no bold run leads it.
func (g *generator) entry() Item {
	it := Item{ID: g.id()}
	switch g.r.IntN(3) {
	case 0:
		it.Title, it.Text = g.title(), g.text(textForm{blockFirst: true, listLast: true})
	case 1:
		it.Title = g.title()
	default:
		it.Text = g.text(textForm{listLast: true})
	}
	return it
}

// kinds are the section kinds other than custom.
var kinds = []string{"intent", "goals", "non_goals", "background", "requirements", "decisions", "split",
	"dependencies", "external_api", "glossary"}

// document is a valid document of a random choice of sections in a random
// order.
func (g *generator) document() *Document {
	doc := &Document{Schema: SchemaURL, SchemaVersion: 1, Title: g.title(), Status: "draft", Sections: []Section{}}
	for _, i := range g.r.Perm(len(kinds)) {
		if !g.chance(4) {
			doc.Sections = append(doc.Sections, g.section(kinds[i]))
		}
	}
	for range g.r.IntN(3) {
		at := g.r.IntN(len(doc.Sections) + 1)
		doc.Sections = append(doc.Sections[:at], append([]Section{g.section("custom")}, doc.Sections[at:]...)...)
	}
	return doc
}

// section is a section of kind with a text, items, both or neither, in the
// form of its kind.
func (g *generator) section(kind string) Section {
	s := Section{ID: strings.ReplaceAll(kind, "_", "-"), Kind: kind}
	if kind == "custom" {
		s.ID, s.Title = g.id(), g.pick(customTitles)
	}
	if kind == "intent" {
		s.Text = g.text(textForm{listLast: true})
		return s
	}
	if g.chance(2) {
		s.Text = g.text(textForm{})
	}
	switch kind {
	case "requirements":
		s.Items = g.requirements()
	case "decisions":
		s.Items = g.decisions()
	case "split":
		s.Items = g.parts()
	case "external_api":
		s.Items = g.externalPackages()
	default:
		for range g.r.IntN(6) {
			s.Items = append(s.Items, g.entry())
		}
	}
	return s
}

// requirements are untitled tagged requirements of one paragraph or one
// block, then areas, some of them flows, with texts of any form.
func (g *generator) requirements() []Item {
	var items []Item
	for range g.r.IntN(3) {
		text := g.paragraph(false)
		if g.chance(3) {
			text = g.block(false)
		}
		items = append(items, Item{ID: g.id(), Tag: g.pick([]string{"constraint", "flow"}), Text: text})
	}
	for range g.r.IntN(6) {
		it := Item{ID: g.id(), Title: g.title()}
		if g.chance(4) {
			it.Tag = "flow"
		}
		if !g.chance(4) {
			it.Text = g.text(textForm{blockFirst: true, listLast: true})
		}
		items = append(items, it)
	}
	return items
}

// decisions are one to four decisions, or ten or eleven so that a number of
// two digits is among them, each in one of the three states, with or without
// a question, a text and a reason, never with neither question nor text.
func (g *generator) decisions() []Item {
	n := 1 + g.r.IntN(4)
	if g.chance(5) {
		n = 10 + g.r.IntN(2)
	}
	items := make([]Item, n)
	for i := range items {
		it := Item{ID: g.id(), State: g.pick([]string{"settled", "provisional", "open"})}
		provisional := it.State != "settled"
		hasTitle := !g.chance(3)
		if hasTitle {
			it.Title = g.title()
		}
		if !hasTitle || !g.chance(3) {
			it.Text = g.text(textForm{blockFirst: hasTitle || provisional, listLast: true, provisional: provisional})
		}
		if g.chance(2) {
			it.Reason = g.sentence(provisional)
		}
		items[i] = it
	}
	return items
}

// parts are one to five parts with texts, each after some of the parts
// before it.
func (g *generator) parts() []Item {
	names := make([]string, len(partNames))
	copy(names, partNames)
	g.r.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	items := make([]Item, 1+g.r.IntN(5))
	for i := range items {
		it := Item{ID: names[i], Text: g.text(textForm{blockFirst: true, listLast: true})}
		for _, k := range g.r.Perm(i)[:g.r.IntN(min(i, 2)+1)] {
			it.After = append(it.After, names[k])
		}
		items[i] = it
	}
	return items
}

// externalPackages are up to three packages, each titled, with or without a
// text, in every state or none.
func (g *generator) externalPackages() []Item {
	var items []Item
	for range g.r.IntN(4) {
		it := Item{ID: g.id(), Title: g.pick(apiTitles), State: g.pick([]string{"", "verified", "unverified", "not_found"})}
		if !g.chance(3) {
			it.Text = g.text(textForm{blockFirst: true, listLast: true})
		}
		items = append(items, it)
	}
	return items
}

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
