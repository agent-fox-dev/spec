package prddoc

import (
	"strconv"
	"strings"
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
		"# " + doc.Title,
	}
	for _, s := range doc.Sections {
		blocks = append(blocks, "## "+heading(s))
		if text := prose(s.Text); text != "" {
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
	if s.Title != "" {
		return s.Title
	}
	return s.ID
}

// prose is a text as the author wrote it, less its trailing newlines: they
// are not part of the paragraph, and the render places the empty lines
// between blocks itself (ADR 32). Nothing else is trimmed, wrapped or
// escaped, so the intent is its section's text byte for byte.
func prose(text string) string {
	return strings.TrimRight(text, "\n")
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
	text := prose(it.Text)
	switch {
	case it.Title == "":
		return text
	case strings.ContainsAny(it.Title[len(it.Title)-1:], ".?!:") || text == "":
		return lead("**"+it.Title+"**", text)
	default:
		return lead("**"+it.Title+".**", text)
	}
}

// term is a glossary entry: the bold term, a colon, its meaning.
func term(it Item) string {
	text := prose(it.Text)
	switch {
	case it.Title == "":
		return text
	case text == "":
		return "**" + it.Title + "**"
	default:
		return lead("**"+it.Title+"**:", text)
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
		entry := indented("- "+form(it), indent, indent+"  ")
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
		entry := indented(marker+form(it), "", under)
		if len(it.Items) > 0 {
			entry += "\n" + listEntries(it.Items, under, titled)
		}
		entries = append(entries, entry)
	}
	return strings.Join(entries, "\n")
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
	if it.Title != "" {
		question = "**" + it.Title + "**"
	}
	entry := lead(strings.Join(nonEmpty(question, markers[it.State]), " "), prose(it.Text))
	if reason := prose(it.Reason); reason != "" {
		entry = strings.Join(nonEmpty(entry, "Why: "+reason), " ")
	}
	return entry
}

// part is a part of a split under the name of the package it becomes, its
// text, and the parts it builds on.
func part(it Item) string {
	entry := "**" + packageName(it.ID) + "**"
	if text := prose(it.Text); text != "" {
		entry = lead(entry+":", text)
	}
	if len(it.After) > 0 {
		names := make([]string, len(it.After))
		for i, id := range it.After {
			names[i] = packageName(id)
		}
		entry += " After: " + strings.Join(names, ", ") + "."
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
	labels     = map[string]string{"flow": "End-to-end flow: ", "constraint": "Constraint: "}
)

// requirementItems writes a titled requirement as an area, its title as a
// heading and its text below it, an untitled one as a paragraph, and the
// items of either as paragraphs after it, in the document's order.
func requirementItems(items []Item) string {
	var blocks []string
	for _, it := range items {
		if it.Title != "" {
			blocks = append(blocks, "### "+areaLabels[it.Tag]+it.Title, prose(it.Text))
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

// labelled is a requirement as a paragraph, led by the label of its tag.
func labelled(it Item) string {
	body := titled(it)
	if body == "" {
		return ""
	}
	return labels[it.Tag] + body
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
		if it.Title != "" {
			blocks = append(blocks, "### "+it.Title)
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
