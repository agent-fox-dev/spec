package prddoc

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// ImportError is why Import refused a Markdown file: the reason, and the
// line it concerns, counted from 1, or 0 when it concerns no line.
type ImportError struct {
	Line   int
	Reason string
}

func (e *ImportError) Error() string {
	if e.Line == 0 {
		return e.Reason
	}
	return fmt.Sprintf("%s (line %d)", e.Reason, e.Line)
}

// kindOfHeading is the kind of each heading the format gives one, by the
// heading in lower case: an author's case is not the author's meaning.
var kindOfHeading = func() map[string]string {
	m := make(map[string]string, len(headings))
	for kind, h := range headings {
		m[strings.ToLower(h)] = kind
	}
	return m
}()

var (
	// prdFileName is the name of a PRD file, NN-name.md; the schema's
	// patterns decide whether its number and name are a document's id and
	// name.
	prdFileName = regexp.MustCompile(`^([0-9]{2,})-(.+)\.md$`)
	docName     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// Import reads a Markdown PRD into a document: the # title, and a section
// for every ## heading, in the file's order, of the kind its heading names,
// or custom. path is the name the Markdown was given under: it is the
// document's source, and a base name NN-name.md gives its id and name. It
// reads no file and no clock, so the same Markdown always gives the same
// document (ADR 14), and it sets no x- key, which are an application's data
// (ADR 18).
//
// Lines inside a fenced block are text, never a heading. A first line that
// is an HTML comment, as a render opens with, is skipped; text between the
// title and the first ## heading is the custom section preamble. Each
// section keeps its body, less the empty lines around it, as its text.
//
// A file that is empty, opens with frontmatter, has no # title before its
// first ## heading or has a second # title is refused with an *ImportError.
func Import(markdown []byte, path string) (*Document, error) {
	md := string(markdown)
	if strings.TrimSpace(md) == "" {
		return nil, &ImportError{Reason: "the file is empty: a PRD has a # title and its sections"}
	}
	lines := scan(md)
	if strings.TrimRight(lines[0].text, " \t\r") == "---" {
		return nil, &ImportError{Line: 1, Reason: "the file opens with frontmatter (---), which a PRD document has no place for: remove it, or move what it says into the text"}
	}
	start := 0
	if isComment(lines[0].text) {
		start = 1
	}
	title, err := findTitle(lines, start)
	if err != nil {
		return nil, err
	}

	doc := &Document{
		Schema:        SchemaURL,
		SchemaVersion: 1,
		Title:         lines[title].heading,
		Status:        "draft",
		Source:        filepath.ToSlash(path),
		Sections:      []Section{},
	}
	if m := prdFileName.FindStringSubmatch(filepath.Base(path)); m != nil && docName.MatchString(m[2]) {
		doc.ID, doc.Name = m[1], m[2]
	}

	ids := idTable{}
	first := nextSection(lines, start)
	var preamble []string
	for i := start; i < first; i++ {
		if i != title {
			preamble = append(preamble, lines[i].text)
		}
	}
	if text := bodyText(preamble); text != "" {
		doc.Sections = append(doc.Sections, Section{ID: ids.unique("preamble"), Kind: "custom", Title: "Preamble", Text: text})
	}

	used := map[string]bool{}
	for i := first; i < len(lines); {
		end := nextSection(lines, i+1)
		heading := lines[i].heading
		var s Section
		if kind, ok := kindOfHeading[strings.ToLower(heading)]; ok && !used[kind] {
			used[kind] = true
			s = Section{ID: ids.unique(strings.ReplaceAll(kind, "_", "-")), Kind: kind}
		} else {
			// A document holds each kind once, so a second use of a kind's
			// heading is a section of the author's own.
			s = Section{ID: ids.unique(slug(heading)), Kind: "custom", Title: heading}
		}
		s.Text = bodyText(lineTexts(lines[i+1 : end]))
		doc.Sections = append(doc.Sections, s)
		i = end
	}
	return doc, nil
}

// findTitle is the index of the one # title line at or after start, or the
// refusal of a file with none before its first ## heading, or with two.
func findTitle(lines []mdLine, start int) (int, error) {
	title := -1
	for i := start; i < len(lines); i++ {
		switch lines[i].level {
		case 1:
			if title >= 0 {
				return 0, &ImportError{Line: i + 1, Reason: fmt.Sprintf("a second # title, after the one on line %d: a PRD has one title", title+1)}
			}
			title = i
		case 2:
			if title < 0 {
				return 0, &ImportError{Line: i + 1, Reason: "no title: a ## heading comes before any # title line"}
			}
		}
	}
	if title < 0 {
		return 0, &ImportError{Line: 1, Reason: "no title: the file has no # title line outside a fenced block"}
	}
	return title, nil
}

// mdLine is one line of the Markdown, and the heading it is, if it is one.
type mdLine struct {
	text string
	// level is 1, 2 or 3 for a heading of that many # outside a fenced
	// block, and 0 for any other line.
	level int
	// heading is the heading's text, without the white space around it.
	heading string
}

// scan cuts md into its lines, without the line end of the last one, and
// reads which are headings: a line starting with one to three # and a
// space, with text after it, outside a fenced block. Deeper headings are
// text.
func scan(md string) []mdLine {
	raw := strings.Split(strings.TrimSuffix(md, "\n"), "\n")
	out := make([]mdLine, len(raw))
	var open *fence
	for i, text := range raw {
		out[i].text = text
		if open != nil {
			if open.closedBy(text) {
				open = nil
			}
			continue
		}
		if open = opensFence(text); open == nil {
			out[i].level, out[i].heading = headingOf(text)
		}
	}
	return out
}

// headingOf is the level and the text of a heading line, or 0 and "" for a
// line that is none.
func headingOf(text string) (int, string) {
	for level := 1; level <= 3; level++ {
		prefix := strings.Repeat("#", level) + " "
		if !strings.HasPrefix(text, prefix) {
			continue
		}
		if h := strings.TrimSpace(text[len(prefix):]); h != "" {
			return level, h
		}
		break
	}
	return 0, ""
}

// fence is an open fenced block: the character of its fence and how many
// of it opened the block.
type fence struct {
	char byte
	n    int
}

// opensFence is the fence a line opens, after its leading white space:
// three or more backticks or tildes. It is nil for any other line.
func opensFence(text string) *fence {
	t := strings.TrimLeft(text, " \t")
	if t == "" || t[0] != '`' && t[0] != '~' {
		return nil
	}
	n := len(t) - len(strings.TrimLeft(t, t[:1]))
	if n < 3 {
		return nil
	}
	return &fence{char: t[0], n: n}
}

// closedBy reports whether text closes the block: after its leading white
// space, at least as many of the fence's character, and nothing after them
// but white space.
func (f *fence) closedBy(text string) bool {
	t := strings.TrimLeft(text, " \t")
	rest := strings.TrimLeft(t, string(f.char))
	return len(t)-len(rest) >= f.n && strings.TrimSpace(rest) == ""
}

// isComment reports whether a line is an HTML comment on its own.
func isComment(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, "<!--") && strings.HasSuffix(t, "-->")
}

// nextSection is the index of the first ## heading at or after from, or
// the number of lines when there is none.
func nextSection(lines []mdLine, from int) int {
	for i := from; i < len(lines); i++ {
		if lines[i].level == 2 {
			return i
		}
	}
	return len(lines)
}

// lineTexts are the texts of lines.
func lineTexts(lines []mdLine) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.text
	}
	return out
}

// bodyText is lines as one text, less the empty lines before and after it; the
// lines between are kept byte for byte, so the intent's text is what the
// author wrote.
func bodyText(lines []string) string {
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// idTable is the ids a document has given so far, so that each is unique in
// it: a section's and an item's alike.
type idTable map[string]bool

// unique is id, or when it is taken, the first of id-2, id-3, … that is not.
func (t idTable) unique(id string) string {
	candidate := id
	for n := 2; t[candidate]; n++ {
		candidate = fmt.Sprintf("%s-%d", id, n)
	}
	t[candidate] = true
	return candidate
}
