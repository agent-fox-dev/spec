package prddoc

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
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
// A line ends in a line feed, or a carriage return and a line feed, and a
// byte order mark before the first line is not read. Lines inside a fenced
// block are text, never a heading or a list entry. A
// first line that is an HTML comment, as a render opens with, is skipped;
// text between the title and the first ## heading is the custom section
// preamble. The intent keeps its body, less the empty lines around it, as
// its text. Requirements and Verified External API make an item of each ###
// heading; any other section whose body is an optional text and one list to
// its end makes an item of each entry, and keeps a body of any other form
// whole as its text. Every section and item gets an id unique in the
// document, in document order. Import infers no refs, covers, suggested
// marks or authors, and nests no items.
//
// A file that is empty, opens with frontmatter, has no # title before its
// first ## heading or has a second # title is refused with an *ImportError.
func Import(markdown []byte, path string) (*Document, error) {
	// Some editors open a UTF-8 file with a byte order mark, which is no
	// part of its first line.
	md := strings.TrimPrefix(string(markdown), "\uFEFF")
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
			s = Section{ID: ids.unique(slug(heading, "")), Kind: "custom", Title: heading}
		}
		body := lines[i+1 : end]
		switch s.Kind {
		case "intent":
			// Activation hashes the intent's text, so it is the body as written.
			s.Text = bodyText(lineTexts(body))
		case "requirements":
			s.Text, s.Items = requirements(body, ids)
		case "external_api":
			s.Text, s.Items = externalPackageItems(body, ids)
		default:
			s.Text, s.Items = listSection(s.Kind, body, ids)
		}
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
	// inFence is set for a line inside a fenced block opened on an earlier
	// line, its closing fence included.
	inFence bool
	// heading is the heading's text, without the white space around it.
	heading string
}

// scan cuts md into its lines, a line feed or a carriage return and a line
// feed ending each, without the line end of the last one, and reads which
// are headings: a line starting with one to three # and a
// space, with text after it, outside a fenced block. Deeper headings are
// text.
func scan(md string) []mdLine {
	raw := strings.Split(strings.TrimSuffix(md, "\n"), "\n")
	out := make([]mdLine, len(raw))
	var open *fence
	for i, text := range raw {
		text = strings.TrimSuffix(text, "\r")
		out[i].text = text
		if open != nil {
			out[i].inFence = true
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
// three or more backticks or tildes, and for backticks an info string
// without one, as CommonMark has it: a line such as "```x``` is code" is
// inline code. It is nil for any other line.
func opensFence(text string) *fence {
	t := strings.TrimLeft(text, " \t")
	if t == "" || t[0] != '`' && t[0] != '~' {
		return nil
	}
	info := strings.TrimLeft(t, t[:1])
	n := len(t) - len(info)
	if n < 3 || t[0] == '`' && strings.Contains(info, "`") {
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

// listEntry is one top-level entry of a list: whether its marker is a
// number, and the entry without its marker, its continuation lines dedented
// by the marker's width.
type listEntry struct {
	numbered bool
	body     string
}

// listMarker is the marker of a line that begins a list entry: -, * or +,
// or a number and a full stop, then a space.
var listMarker = regexp.MustCompile(`^(?:[-*+]|[0-9]{1,9}\.) `)

// readList reads a body that is an optional text and then one list running
// to its end: the text, and the entries. ok is false for a body of any
// other form: no list, a line at the start of a line that begins no entry
// after the list has begun, a list whose marker changes, which Markdown
// reads as a second list, or an entry with nothing in it.
func readList(body []mdLine) (text string, entries []listEntry, ok bool) {
	first := slices.IndexFunc(body, func(l mdLine) bool { return !l.inFence && listMarker.MatchString(l.text) })
	if first < 0 {
		return "", nil, false
	}
	var family string
	var lines []string
	width := 0
	done := func() bool {
		if len(lines) == 0 {
			return true
		}
		entry := bodyText(lines)
		entries = append(entries, listEntry{numbered: family == ".", body: entry})
		return strings.TrimSpace(entry) != ""
	}
	for _, l := range body[first:] {
		marker := ""
		if !l.inFence {
			marker = listMarker.FindString(l.text)
		}
		switch {
		case marker != "":
			f := marker[len(marker)-2 : len(marker)-1]
			if family != "" && f != family || !done() {
				return "", nil, false
			}
			family, width, lines = f, len(marker), []string{l.text[len(marker):]}
		case l.inFence || strings.TrimSpace(l.text) == "" || l.text[0] == ' ' || l.text[0] == '\t':
			// A continuation line, or an empty line inside the entry or between
			// two entries; bodyText drops the empty lines at an entry's end.
			lines = append(lines, dedent(l.text, width))
		default:
			return "", nil, false
		}
	}
	if !done() {
		return "", nil, false
	}
	return bodyText(lineTexts(body[:first])), entries, true
}

// dedent is line less at most width leading spaces: the indentation that
// makes it continue a list entry whose marker is width wide.
func dedent(line string, width int) string {
	n := len(line) - len(strings.TrimLeft(line, " "))
	return line[min(n, width):]
}

// listSection reads the body of a section other than the intent,
// Requirements and Verified External API. A body that is an optional text
// and one list is that text and an item per entry: a decision in Design
// Decisions and a part in Sequencing where the list is numbered, a titled
// entry otherwise. Any other body is the section's text whole: guessing
// where an item ends would lose or reorder prose.
func listSection(kind string, body []mdLine, ids idTable) (string, []Item) {
	text, entries, ok := readList(body)
	if !ok {
		return bodyText(lineTexts(body)), nil
	}
	items := make([]Item, 0, len(entries))
	// given is the id each part was given, by its name with hyphens: an id
	// an earlier piece took gives the part another, and the parts after it
	// must name that one.
	given := map[string]string{}
	for _, e := range entries {
		var it Item
		isPart := false
		switch {
		case kind == "decisions" && e.numbered:
			it = decisionItem(e.body)
		case kind == "split" && e.numbered:
			if it, isPart = partItem(e.body); !isPart {
				it = titledItem(e.body)
			}
		default:
			it = titledItem(e.body)
		}
		name := it.ID
		it = withID(it, ids)
		if _, seen := given[name]; isPart && !seen {
			given[name] = it.ID
		}
		items = append(items, it)
	}
	// Only once every part has its id, so that a part may name one after it.
	for _, it := range items {
		for j, name := range it.After {
			if id, ok := given[name]; ok {
				it.After[j] = id
			}
		}
	}
	return text, items
}

// withID is it with its id made unique in the document: the id it has, a
// part's, or else the slug of its title or text.
func withID(it Item, ids idTable) Item {
	if it.ID == "" {
		it.ID = slug(it.Title, it.Text)
	}
	it.ID = ids.unique(it.ID)
	return it
}

// boldLead splits an entry that opens with a bold run on one line into the
// run's text and what follows it.
func boldLead(entry string) (bold, rest string, ok bool) {
	inner, found := strings.CutPrefix(entry, "**")
	if !found {
		return "", "", false
	}
	end := strings.Index(inner, "**")
	if end <= 0 || strings.Contains(inner[:end], "\n") {
		return "", "", false
	}
	return inner[:end], inner[end+2:], true
}

// afterLead is the text that follows a lead: on the lead's line after one
// space, or, where the lead stands alone on its line, the block after it
// (ADR 32).
func afterLead(rest string) string {
	switch {
	case strings.HasPrefix(rest, " "):
		return rest[1:]
	case strings.HasPrefix(rest, "\n"):
		return bodyText(strings.Split(rest, "\n"))
	}
	return rest
}

// leads reports whether rest can follow a lead: nothing, or a space or a
// line end before the text.
func leads(rest string) bool {
	return rest == "" || rest[0] == ' ' || rest[0] == '\n'
}

// titledItem is a list entry as an item: a bold run at its start is the
// title where a colon follows it, where it ends in a mark of its own inside
// the bold, or where it is the whole entry, less one closing full stop, which
// the render adds; any other entry is text alone.
func titledItem(entry string) Item {
	if bold, rest, ok := boldLead(entry); ok {
		switch {
		case strings.HasPrefix(rest, ":"):
			return Item{Title: bold, Text: afterLead(rest[1:])}
		case strings.ContainsAny(bold[len(bold)-1:], ".?!:") && leads(rest):
			if title := strings.TrimSuffix(bold, "."); title != "" {
				return Item{Title: title, Text: afterLead(rest)}
			}
		case rest == "":
			return Item{Title: bold}
		}
	}
	return Item{Text: entry}
}

// stateMarkers are the states a marker after a decision's number or
// question sets, in the order they are tried.
var stateMarkers = []string{"provisional", "open"}

// provisionalWord finds the word provisional in any case, and not inside
// another word.
var provisionalWord = regexp.MustCompile(`(?i)\bprovisional\b`)

// decisionItem is a numbered entry of Design Decisions as a decision: a bold
// run at its start followed by a space is the question; a marker of a state
// after the number or the question sets the state and is not kept, and
// without one the state is provisional where the entry holds the word, and
// settled otherwise; "Why: " splits off the reason.
func decisionItem(entry string) Item {
	var it Item
	rest, sep := entry, ""
	if bold, after, ok := boldLead(entry); ok && leads(after) {
		it.Title, rest, sep = bold, after, " "
	}
	for _, state := range stateMarkers {
		if after, ok := strings.CutPrefix(rest, sep+markers[state]); ok && leads(after) {
			it.State, rest, sep = state, after, " "
			break
		}
	}
	if sep != "" {
		rest = afterLead(rest)
	}
	it.Text, it.Reason = splitWhy(rest)
	if it.State == "" {
		it.State = "settled"
		if provisionalWord.MatchString(entry) {
			it.State = "provisional"
		}
	}
	if it.Title == "" && it.Text == "" {
		// Nothing but a marker or a reason: the entry is its own text.
		it.Text, it.Reason = entry, ""
	}
	return it
}

// splitWhy splits the reason off a decision's text: what follows "Why: "
// after a space, or at the start of a line, outside a fenced block. A text
// with no reason is returned whole.
func splitWhy(text string) (string, string) {
	lines := scan(text)
	for i, l := range lines {
		if l.inFence || opensFence(l.text) != nil {
			continue
		}
		at := 0
		if !strings.HasPrefix(l.text, "Why: ") {
			if at = strings.Index(l.text, " Why: ") + 1; at == 0 {
				continue
			}
		}
		before := append(lineTexts(lines[:i]), l.text[:at])
		reason := bodyText(append([]string{l.text[at+len("Why: "):]}, lineTexts(lines[i+1:])...))
		if strings.TrimSpace(reason) == "" {
			continue
		}
		return strings.TrimRight(bodyText(before), " "), reason
	}
	return text, ""
}

// packageNamePattern is a part's name as Sequencing writes it: snake_case, from a
// letter, so that with hyphens it is an id.
var packageNamePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// partItem is a numbered entry of Sequencing written "**name**: text" as a
// part: its id the package name with hyphens, its text without a closing
// "After: names.", and after those names with hyphens. ok is false for an
// entry of another form, or one with no text, which a part needs.
func partItem(entry string) (Item, bool) {
	name, rest, ok := boldLead(entry)
	if !ok || !packageNamePattern.MatchString(name) || !strings.HasPrefix(rest, ":") {
		return Item{}, false
	}
	text, after := splitAfter(afterLead(rest[1:]))
	if text == "" {
		return Item{}, false
	}
	return Item{ID: strings.ReplaceAll(name, "_", "-"), Text: text, After: after}, true
}

// splitAfter splits the parts a part builds on off its text: a closing
// "After: names." on its last line, after a space or at the line's start,
// outside a fenced block. A text without one, or whose names are not each
// a package name named once, is returned whole.
func splitAfter(text string) (string, []string) {
	lines := scan(text)
	last := lines[len(lines)-1]
	if last.inFence {
		return text, nil
	}
	at := strings.LastIndex(last.text, " After: ") + 1
	if at == 0 && !strings.HasPrefix(last.text, "After: ") {
		return text, nil
	}
	list, ok := strings.CutSuffix(last.text[at+len("After: "):], ".")
	if !ok {
		return text, nil
	}
	var after []string
	for name := range strings.SplitSeq(list, ", ") {
		id := strings.ReplaceAll(name, "_", "-")
		if !packageNamePattern.MatchString(name) || slices.Contains(after, id) {
			return text, nil
		}
		after = append(after, id)
	}
	before := append(lineTexts(lines[:len(lines)-1]), last.text[:at])
	return strings.TrimRight(bodyText(before), " "), after
}

// areaHeadings are the ### headings of body, by index, in order.
func areaHeadings(body []mdLine) []int {
	var at []int
	for i, l := range body {
		if l.level == 3 {
			at = append(at, i)
		}
	}
	return at
}

// areaText is the text under the ### heading at index i of body, up to the
// next one or the body's end.
func areaText(body []mdLine, at []int, k int) []mdLine {
	end := len(body)
	if k+1 < len(at) {
		end = at[k+1]
	}
	return body[at[k]+1 : end]
}

// requirements reads the body of Requirements: the text before its first
// ### heading, less the closing paragraphs labelled as constraints or
// flows, which are untitled tagged items placed first, and an item per ###
// heading with everything under it as its text. An area is never split
// (PRD 10 decision 2), so a label inside one stays in its text.
func requirements(body []mdLine, ids idTable) (string, []Item) {
	at := areaHeadings(body)
	pre := body
	if len(at) > 0 {
		pre = body[:at[0]]
	}
	text, items := closingLabelled(pre)
	for i := range items {
		items[i] = withID(items[i], ids)
	}
	for k, i := range at {
		it := Item{Title: body[i].heading, Text: bodyText(lineTexts(areaText(body, at, k)))}
		if title, ok := strings.CutPrefix(it.Title, areaLabels["flow"]); ok && strings.TrimSpace(title) != "" {
			it.Title, it.Tag = strings.TrimSpace(title), "flow"
		}
		items = append(items, withID(it, ids))
	}
	return text, items
}

// labelTags are the tags of the labels that open a requirement written as a
// paragraph.
var labelTags = func() map[string]string {
	m := make(map[string]string, len(labels))
	for tag, label := range labels {
		m[label] = tag
	}
	return m
}()

// labelOf reads the first line of a paragraph opened by the label of a tag: the tag and the
// text after the label on its first line. The text is empty where the label
// stands alone.
func labelOf(first string) (tag, rest string, ok bool) {
	for label, tag := range labelTags {
		if first == label {
			return tag, "", true
		}
		if rest, found := strings.CutPrefix(first, label+" "); found {
			return tag, rest, true
		}
	}
	return "", "", false
}

// closingLabelled splits the text before the first area into the text that
// stays the section's and the run of labelled paragraphs that closes it,
// each an untitled item tagged by its label, its text the paragraph less the
// label. A label alone on its paragraph leads the block after it, as the
// render writes one only before a block (ADR 32); before a paragraph it
// labels nothing, and stays in the text like an unlabelled paragraph. A
// labelled paragraph followed by an unlabelled one stays in the text.
func closingLabelled(pre []mdLine) (string, []Item) {
	paras := paragraphs(pre)
	run := -1
	var items []Item
	for k := 0; k < len(paras); k++ {
		p := paras[k]
		tag, rest, ok := labelOf(pre[p[0]].text)
		lines := append([]string{rest}, lineTexts(pre[p[0]+1:p[1]])...)
		if ok && bodyText(lines) == "" && k+1 < len(paras) && opensWithBlock(pre[paras[k+1][0]].text) {
			k++
			lines = lineTexts(pre[paras[k][0]:paras[k][1]])
		}
		if !ok || bodyText(lines) == "" {
			run, items = -1, nil
			continue
		}
		if run < 0 {
			run = p[0]
		}
		items = append(items, Item{Tag: tag, Text: bodyText(lines)})
	}
	if run < 0 {
		return bodyText(lineTexts(pre)), nil
	}
	return bodyText(lineTexts(pre[:run])), items
}

// paragraphs are the runs of lines of body between empty lines outside a
// fenced block, each as the index of its first line and of the line after
// its last.
func paragraphs(body []mdLine) [][2]int {
	var out [][2]int
	empty := func(l mdLine) bool { return !l.inFence && strings.TrimSpace(l.text) == "" }
	for i := 0; i < len(body); {
		if empty(body[i]) {
			i++
			continue
		}
		j := i
		for j < len(body) && !empty(body[j]) {
			j++
		}
		out = append(out, [2]int{i, j})
		i = j
	}
	return out
}

// statesOfStatus are the states the closing status line of an external
// package names.
var statesOfStatus = func() map[string]string {
	m := make(map[string]string, len(statuses))
	for state, line := range statuses {
		m[line] = state
	}
	return m
}()

// externalPackageItems reads the body of Verified External API: the text
// before its first ### heading, and an item per ### heading with what stands
// under it as its text, less a closing status line, which sets its state.
// A body without a ### heading is the section's text whole.
func externalPackageItems(body []mdLine, ids idTable) (string, []Item) {
	at := areaHeadings(body)
	if len(at) == 0 {
		return bodyText(lineTexts(body)), nil
	}
	items := make([]Item, 0, len(at))
	for k, i := range at {
		under := areaText(body, at, k)
		for len(under) > 0 && strings.TrimSpace(under[len(under)-1].text) == "" {
			under = under[:len(under)-1]
		}
		it := Item{Title: body[i].heading}
		if n := len(under); n > 0 && !under[n-1].inFence {
			if state, ok := statesOfStatus[strings.TrimSpace(under[n-1].text)]; ok {
				it.State, under = state, under[:n-1]
			}
		}
		it.Text = bodyText(lineTexts(under))
		items = append(items, withID(it, ids))
	}
	return bodyText(lineTexts(body[:at[0]])), items
}
