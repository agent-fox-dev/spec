package prddoc

import "strings"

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
		if len(s.Items) > 0 {
			blocks = append(blocks, sectionItems(s))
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

// sectionItems renders the items of a section, every kind as plain list
// entries.
func sectionItems(s Section) string {
	return listEntries(s.Items, "")
}

// listEntries writes items as a tight list, one entry per item, each
// item's own items indented under it.
func listEntries(items []Item, indent string) string {
	entries := make([]string, 0, len(items))
	for _, it := range items {
		entry := indented("- "+strings.Join(nonEmpty(it.Title, prose(it.Text)), " "), indent)
		if len(it.Items) > 0 {
			entry += "\n" + listEntries(it.Items, indent+"  ")
		}
		entries = append(entries, entry)
	}
	return strings.Join(entries, "\n")
}

// indented puts indent before the first line of entry and indent and two
// spaces before each line after it, so that the lines continue the entry;
// an empty line stays empty.
func indented(entry, indent string) string {
	lines := strings.Split(entry, "\n")
	for i, line := range lines {
		switch {
		case line == "":
		case i == 0:
			lines[i] = indent + line
		default:
			lines[i] = indent + "  " + line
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
