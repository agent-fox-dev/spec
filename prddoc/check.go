package prddoc

import "strings"

// The levels of a checklist line: a must line is a condition for handing the
// document to the spec step, a should line only says what is still to do.
const (
	LevelMust   = "must"
	LevelShould = "should"
)

// CheckOptions say where the document that is checked lives.
type CheckOptions struct {
	// File is the document's path, as given; its render is beside it.
	File string
	// Root is the repository the document's file, prd and adr refs are
	// resolved against, absolute.
	Root string
	// SpecsDir is the spec root a spec ref is looked up in, absolute.
	SpecsDir string
}

// Line is one line of a checklist.
type Line struct {
	// Level is LevelMust or LevelShould.
	Level string
	// ID names what the line checks, such as intent or ids_resolve.
	ID string
	// Passed says whether the document meets the line.
	Passed bool
	// About names what a line that did not pass is about: item ids, section
	// ids, targets or paths, each once. It is nil when the line passed.
	About []string
	// Note says why a line that does not apply to the document passed.
	Note string
}

// Checklist is what Check reports of a document.
type Checklist struct {
	// Lines are always all fourteen, in their fixed order, so that a reader
	// can show them as progress without guessing which are missing.
	Lines []Line
	// Ready is true exactly when every must line passed.
	Ready bool
}

// Check reports the checklist of a loaded document: whether it has an
// intent, whether a decision is still open, whether its ids hold together,
// and what a draft still lacks. It never fails: the lines report, and the
// caller decides what a failed line means.
func Check(doc *Document, opts CheckOptions) Checklist {
	lines := []Line{
		checkIntent(doc),
		checkOpenDecisions(doc),
		checkIDs(doc),
		notYet("goals"),
		notYet("non_goals"),
		notYet("background"),
		notYet("requirement_area"),
		notYet("flow"),
		notYet("size"),
		notYet("split_covers"),
		notYet("refs_exist"),
		notYet("packages_in_manifest"),
		notYet("nothing_suggested"),
		notYet("render_current"),
	}
	ready := true
	for _, l := range lines {
		if l.Level == LevelMust && !l.Passed {
			ready = false
		}
	}
	return Checklist{Lines: lines, Ready: ready}
}

// notYet is a should line whose rule is not written yet: it fails, naming
// itself, so that the lines keep their order and count.
func notYet(id string) Line {
	return Line{Level: LevelShould, ID: id, About: []string{id}}
}

// line is a line of level and id that passed when about is empty.
func line(level, id string, about []string) Line {
	return Line{Level: level, ID: id, Passed: len(about) == 0, About: about}
}

// checkIntent passes when a section of kind intent has a text that is not
// only white space; its items do not make it an intent.
func checkIntent(doc *Document) Line {
	for _, s := range doc.Sections {
		if s.Kind == "intent" && strings.TrimSpace(s.Text) != "" {
			return line(LevelMust, "intent", nil)
		}
	}
	return line(LevelMust, "intent", []string{"intent"})
}

// checkOpenDecisions names every decision whose state is open, in list
// order.
func checkOpenDecisions(doc *Document) Line {
	var open []string
	for _, s := range doc.Sections {
		if s.Kind != "decisions" {
			continue
		}
		walkItems(s.Items, func(it *Item) {
			if it.State == "open" {
				open = append(open, it.ID)
			}
		})
	}
	return line(LevelMust, "no_open_decisions", open)
}

// checkIDs treats section ids and item ids, nested ones included, as one id
// space, as the schema says an id is unique in the document. It names every
// id that occurs more than once, then every target of an item ref, a covers
// entry or an after entry that names no id, each once. Each group is in
// document order: sections in order, each section's id before its items,
// each item's id, covers, after and refs before its nested items; a
// duplicate is placed by its first occurrence.
func checkIDs(doc *Document) Line {
	var ids, targets []string
	for _, s := range doc.Sections {
		ids = append(ids, s.ID)
		walkItems(s.Items, func(it *Item) {
			ids = append(ids, it.ID)
			targets = append(targets, it.Covers...)
			targets = append(targets, it.After...)
			for _, r := range it.Refs {
				if r.To == "item" {
					targets = append(targets, r.Target)
				}
			}
		})
	}
	count := map[string]int{}
	for _, id := range ids {
		count[id]++
	}
	var about []string
	named := map[string]bool{}
	for _, id := range ids {
		if count[id] > 1 && !named[id] {
			named[id] = true
			about = append(about, id)
		}
	}
	for _, t := range targets {
		if count[t] == 0 && !named[t] {
			named[t] = true
			about = append(about, t)
		}
	}
	return line(LevelMust, "ids_resolve", about)
}

// walkItems calls f on each item of items and then on its nested items, in
// document order.
func walkItems(items []Item, f func(*Item)) {
	for i := range items {
		f(&items[i])
		walkItems(items[i].Items, f)
	}
}
