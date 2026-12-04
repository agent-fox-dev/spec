package prddoc

import (
	"strconv"
	"strings"
	"unicode"
)

// headings are the section headings of the kinds the format gives one; a
// custom section is headed by its own title.
var headings = map[string]string{
	"intent":       "Intent",
	"goals":        "Goals",
	"non_goals":    "Non-goals",
	"background":   "Background",
	"requirements": "Requirements",
	"decisions":    "Design Decisions",
	"split":        "Sequencing",
	"dependencies": "Dependencies",
	"external_api": "Verified External API",
	"glossary":     "Glossary",
}

// Render returns the Markdown PRD of doc, file being the document's base
// name, which the opening comment names. It reads no file and no clock, so
// equal documents render to equal bytes (ADR 14).
//
// The render shows titles and texts only: ids, suggested markers, refs and
// x- keys are data for tools, and are left out (ADR 18). Blocks are
// separated by one empty line and the render ends with one newline.
func Render(doc *Document, file string) string {
	blocks := []string{
		"<!-- Generated from " + file + ". Do not edit: change that file, or run specp " + file + " --render. -->",
		"# " + oneLine(doc.Title),
	}
	for _, s := range doc.Sections {
		blocks = append(blocks, "## "+heading(s))
		text := prose(s.Text)
		if s.Kind == "intent" {
			text = trimNewlines(s.Text)
		}
		if text != "" {
			blocks = append(blocks, text)
		}
		if items := sectionItems(s); items != "" {
			blocks = append(blocks, items)
		}
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// heading is the heading of a section: its kind's, or for a custom section
// its title, or its id where it has none, so that a section the author wrote
// is never hidden from the reader.
func heading(s Section) string {
	if h, ok := headings[s.Kind]; ok {
		return h
	}
	if title := oneLine(s.Title); title != "" {
		return title
	}
	return s.ID
}

// trimNewlines is a text less its trailing line ends, "\r" and "\n" alike:
// they are not part of the paragraph, and the render places the empty lines
// between blocks itself (ADR 32). Nothing else is trimmed, wrapped or
// escaped, so the intent is its section's text byte for byte.
func trimNewlines(text string) string {
	return strings.TrimRight(text, "\r\n")
}

// prose is a text other than the intent as the author wrote it, less its
// trailing line ends and its leading empty lines, which would otherwise put
// two empty lines in a row or an empty line after a lead; a text of empty
// lines alone is no text (ADR 32).
func prose(text string) string {
	text = trimNewlines(text)
	for {
		line, rest, ok := strings.Cut(text, "\n")
		if !ok || strings.TrimSpace(line) != "" {
			break
		}
		text = rest
	}
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

// oneLine is a title as one line: each run of white space that holds a line
// break is one space, or nothing at either end, since a break would end the
// heading or the bold lead the title is written in. Nothing else is changed:
// a title is Markdown, and its marks are the author's.
func oneLine(title string) string {
	if !strings.ContainsAny(title, "\r\n") {
		return title
	}
	var b strings.Builder
	for len(title) > 0 {
		end := strings.IndexFunc(title, func(r rune) bool { return !unicode.IsSpace(r) })
		if end < 0 {
			end = len(title)
		}
		switch run := title[:end]; {
		case !strings.ContainsAny(run, "\r\n"):
			b.WriteString(run)
		case b.Len() > 0 && end < len(title):
			b.WriteByte(' ')
		}
		title = title[end:]
		word := strings.IndexFunc(title, unicode.IsSpace)
		if word < 0 {
			word = len(title)
		}
		b.WriteString(title[:word])
		title = title[word:]
	}
	return b.String()
}

// sectionItems renders the items of a section in the form its kind gives
// them, which is how a PRD written by hand reads.
func sectionItems(s Section) string {
	switch s.Kind {
	case "requirements":
		return requirementItems(s.Items)
	case "decisions":
		return numbered(s.Items, decision)
	case "split":
		return numbered(s.Items, part)
	case "external_api":
		return externalPackages(s.Items)
	case "glossary":
		return listEntries(s.Items, "", term)
	default:
		return listEntries(s.Items, "", titled)
	}
}

// titled is an item led by its bold title, closed by a full stop unless the
// title ends in a mark of its own, then its text; either alone where the
// item has only one.
func titled(it Item) string {
	title, text := oneLine(it.Title), prose(it.Text)
	switch {
	case title == "":
		return text
	case strings.ContainsAny(title[len(title)-1:], ".?!:") || text == "":
		return lead("**"+title+"**", text)
	default:
		return lead("**"+title+".**", text)
	}
}

// term is a glossary entry: the bold term, a colon, its meaning.
func term(it Item) string {
	title, text := oneLine(it.Title), prose(it.Text)
	switch {
	case title == "":
		return text
	case text == "":
		return "**" + title + "**"
	default:
		return lead("**"+title+"**:", text)
	}
}

// lead puts head before text: on the same line, or, where the text opens
// with a block of its own such as a list or a fenced block, alone on its
// line with an empty line after it, since the block would not begin on the
// line of the head (ADR 32).
func lead(head, text string) string {
	switch {
	case head == "":
		return text
	case text == "":
		return head
	case opensWithBlock(text):
		return head + "\n\n" + text
	default:
		return head + " " + text
	}
}

// trail puts trailer after entry, whose text is text: on the entry's last
// line, or, where that line belongs to a block such as a list or a fenced
// block, as a paragraph of its own after one empty line, since on the
// block's line it would join the block (ADR 32).
func trail(entry, text, trailer string) string {
	switch {
	case entry == "":
		return trailer
	case endsInBlock(text):
		return entry + "\n\n" + trailer
	default:
		return entry + " " + trailer
	}
}

// endsInBlock reports whether the last line of text belongs to a block that
// is not a paragraph: an open or closed fenced block, a list item or a line
// continuing it, a table row, a quote, or an indented block. Only a
// paragraph begun after an empty line, outside a fenced block, ends it.
func endsInBlock(text string) bool {
	inBlock, afterEmpty, fence := false, true, ""
	for line := range strings.SplitSeq(text, "\n") {
		bare := strings.TrimLeft(line, " \t")
		switch {
		case fence != "":
			if strings.HasPrefix(bare, fence) {
				fence = ""
			}
		case strings.TrimSpace(line) == "":
			afterEmpty = true
			continue
		case strings.HasPrefix(bare, "```") || strings.HasPrefix(bare, "~~~"):
			fence, inBlock = bare[:3], true
		case opensWithBlock(bare):
			inBlock = true
		case afterEmpty:
			// An indented line after an empty one continues a list item, or
			// is a block of its own; any other begins a paragraph.
			inBlock = line != bare && (inBlock || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t"))
		}
		afterEmpty = false
	}
	return inBlock
}

// blockOpeners are the beginnings of a line that opens a Markdown block other
// than a paragraph: a list item, a fenced block, a table row, a quote.
var blockOpeners = []string{"- ", "* ", "+ ", "```", "~~~", "|", ">"}

// opensWithBlock reports whether the first line of text opens a block that
// is not a paragraph: one of blockOpeners, or a numbered list item.
func opensWithBlock(text string) bool {
	for _, opener := range blockOpeners {
		if strings.HasPrefix(text, opener) {
			return true
		}
	}
	digits := strings.TrimLeft(text, "0123456789")
	return len(digits) < len(text) && (strings.HasPrefix(digits, ". ") || strings.HasPrefix(digits, ") "))
}

// listEntries writes items as a tight list, one entry per item in the form
// of form, each item's own items indented under it.
func listEntries(items []Item, indent string, form func(Item) string) string {
	entries := make([]string, 0, len(items))
	for _, it := range items {
		entry := indented(mark("- ", form(it)), indent, indent+"  ")
		if len(it.Items) > 0 {
			entry += "\n" + listEntries(it.Items, indent+"  ", form)
		}
		entries = append(entries, entry)
	}
	return strings.Join(entries, "\n")
}

// numbered writes items as a tight numbered list from 1, in list order,
// each in the form of form. The lines after an entry's first, and its own
// items, are indented by the width of its number so that they continue it.
func numbered(items []Item, form func(Item) string) string {
	entries := make([]string, 0, len(items))
	for i, it := range items {
		marker := strconv.Itoa(i+1) + ". "
		under := strings.Repeat(" ", len(marker))
		entry := indented(mark(marker, form(it)), "", under)
		if len(it.Items) > 0 {
			entry += "\n" + listEntries(it.Items, under, titled)
		}
		entries = append(entries, entry)
	}
	return strings.Join(entries, "\n")
}

// mark puts a list marker before body; an entry with no body is its marker
// alone, with no space after it.
func mark(marker, body string) string {
	if body == "" {
		return strings.TrimSuffix(marker, " ")
	}
	return marker + body
}

// markers are the words a decision's state puts after its question; a
// settled decision has none.
var markers = map[string]string{
	"provisional": "(provisional)",
	"open":        "(open)",
}

// decision is the bold question, the marker of its state, the answer and,
// where there is a reason, why.
func decision(it Item) string {
	var question string
	if title := oneLine(it.Title); title != "" {
		question = "**" + title + "**"
	}
	text := prose(it.Text)
	entry := lead(strings.Join(nonEmpty(question, markers[it.State]), " "), text)
	if reason := prose(it.Reason); reason != "" {
		entry = trail(entry, text, "Why: "+reason)
	}
	return entry
}

// part is a part of a split under the name of the package it becomes, its
// text, and the parts it builds on.
func part(it Item) string {
	entry := "**" + packageName(it.ID) + "**"
	text := prose(it.Text)
	if text != "" {
		entry = lead(entry+":", text)
	}
	if len(it.After) > 0 {
		names := make([]string, len(it.After))
		for i, id := range it.After {
			names[i] = packageName(id)
		}
		entry = trail(entry, text, "After: "+strings.Join(names, ", ")+".")
	}
	return entry
}

// packageName is the name of the package a part of a split becomes: its id
// with underscores for hyphens.
func packageName(id string) string {
	return strings.ReplaceAll(id, "-", "_")
}

// areaLabels lead the heading of a tagged requirement area, and labels a
// tagged requirement written as a paragraph: a heading keeps a flow an area
// that a reader, or a later import, can tell apart.
var (
	areaLabels = map[string]string{"flow": "Flow: ", "constraint": "Constraint: "}
	labels     = map[string]string{"flow": "End-to-end flow:", "constraint": "Constraint:"}
)

// requirementItems writes a titled requirement as an area, its title as a
// heading and its text below it, an untitled one as a paragraph, and the
// items of either as paragraphs after it, in the document's order.
func requirementItems(items []Item) string {
	var blocks []string
	for _, it := range items {
		if title := oneLine(it.Title); title != "" {
			blocks = append(blocks, "### "+areaLabels[it.Tag]+title, prose(it.Text))
		} else {
			blocks = append(blocks, labelled(it))
		}
		blocks = append(blocks, requirementPieces(it.Items)...)
	}
	return strings.Join(nonEmpty(blocks...), "\n\n")
}

// requirementPieces are the paragraphs of the pieces of an area, each led by
// its label and its bold title.
func requirementPieces(items []Item) []string {
	var blocks []string
	for _, it := range items {
		blocks = append(blocks, labelled(it))
		blocks = append(blocks, requirementPieces(it.Items)...)
	}
	return blocks
}

// labelled is a requirement as a paragraph, led by the label of its tag:
// before its bold title on the title's line, or, where there is no title,
// as the lead of its text, so that a text opening with a block begins it.
func labelled(it Item) string {
	body := titled(it)
	label := labels[it.Tag]
	if body == "" || label == "" {
		return body
	}
	if oneLine(it.Title) != "" {
		return label + " " + body
	}
	return lead(label, body)
}

// statuses are the status lines of the states of an external package; an
// item without a state has none.
var statuses = map[string]string{
	"verified":   "Status: **verified**",
	"unverified": "Status: **unverified**",
	"not_found":  "Status: **NOT FOUND**",
}

// externalPackages writes each package as its name as a heading, the
// signatures read, and whether they were read.
func externalPackages(items []Item) string {
	var blocks []string
	for _, it := range items {
		if title := oneLine(it.Title); title != "" {
			blocks = append(blocks, "### "+title)
		}
		blocks = append(blocks, prose(it.Text), statuses[it.State])
		if len(it.Items) > 0 {
			blocks = append(blocks, listEntries(it.Items, "", titled))
		}
	}
	return strings.Join(nonEmpty(blocks...), "\n\n")
}

// indented puts first before the first line of entry and rest before each
// line after it, so that the lines continue the entry; an empty line stays
// empty.
func indented(entry, first, rest string) string {
	lines := strings.Split(entry, "\n")
	for i, line := range lines {
		switch {
		case line == "":
		case i == 0:
			lines[i] = first + line
		default:
			lines[i] = rest + line
		}
	}
	return strings.Join(lines, "\n")
}

// nonEmpty is the strings of parts that are not empty.
func nonEmpty(parts ...string) []string {
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
