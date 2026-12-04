package prddoc

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
)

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
// what a draft still lacks, whether what it points at exists, and whether
// the render beside it is current. It reads the repository and the spec
// root, writes nothing and never fetches a url. It never fails: the lines
// report, and the caller decides what a failed line means.
func Check(doc *Document, opts CheckOptions) Checklist {
	lines := []Line{
		checkIntent(doc),
		checkOpenDecisions(doc),
		checkIDs(doc),
		checkContent(doc, "goals"),
		checkContent(doc, "non_goals"),
		checkContent(doc, "background"),
		checkRequirementArea(doc),
		checkFlow(doc),
		checkSize(doc),
		checkSplit(doc),
		checkRefs(doc, opts),
		checkPackages(doc, opts.Root),
		checkSuggested(doc),
		checkRender(doc, opts.File),
	}
	ready := true
	for _, l := range lines {
		if l.Level == LevelMust && !l.Passed {
			ready = false
		}
	}
	return Checklist{Lines: lines, Ready: ready}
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

// checkContent passes the line of a section kind (goals, non_goals or
// background) when a section of that kind has a text that is not only white
// space or at least one item, and names the line otherwise.
func checkContent(doc *Document, kind string) Line {
	for _, s := range doc.Sections {
		if s.Kind == kind && (strings.TrimSpace(s.Text) != "" || len(s.Items) > 0) {
			return line(LevelShould, kind, nil)
		}
	}
	return line(LevelShould, kind, []string{kind})
}

// topItems are the top-level items of every section of kind.
func topItems(doc *Document, kind string) []Item {
	var items []Item
	for _, s := range doc.Sections {
		if s.Kind == kind {
			items = append(items, s.Items...)
		}
	}
	return items
}

// checkRequirementArea passes when the requirements have at least one item;
// a requirements text alone is no area.
func checkRequirementArea(doc *Document) Line {
	if len(topItems(doc, "requirements")) > 0 {
		return line(LevelShould, "requirement_area", nil)
	}
	return line(LevelShould, "requirement_area", []string{"requirements"})
}

// checkFlow passes when a requirement item at either level is tagged flow.
// A lite document is not asked for a flow, so the line does not apply and
// passes with a note.
func checkFlow(doc *Document) Line {
	if doc.Profile == "lite" {
		return Line{Level: LevelShould, ID: "flow", Passed: true,
			Note: "the profile is lite, which asks for no flow"}
	}
	found := false
	for _, s := range doc.Sections {
		if s.Kind != "requirements" {
			continue
		}
		walkItems(s.Items, func(it *Item) {
			if it.Tag == "flow" {
				found = true
			}
		})
	}
	if found {
		return line(LevelShould, "flow", nil)
	}
	return line(LevelShould, "flow", []string{"requirements"})
}

// maxAreas is the most requirement areas one spec package takes, and the
// most areas one part of a split covers.
const maxAreas = 6

// checkSize passes when the requirements have at most maxAreas top-level
// items, or the document says how it splits in at least one part; nested
// items do not count.
func checkSize(doc *Document) Line {
	if len(topItems(doc, "requirements")) <= maxAreas || len(topItems(doc, "split")) > 0 {
		return line(LevelShould, "size", nil)
	}
	return line(LevelShould, "size", []string{"requirements"})
}

// checkSplit passes when the split holds together: every top-level
// requirement item is covered by exactly one part, every covers entry names
// a top-level requirement item, no part covers more than maxAreas, and every
// after entry names a part listed before the part. Whether a part is
// suggested does not matter here. A document with no part has no split to
// check, and the line passes with a note.
//
// The line names the faulty areas, covers targets and parts once each, in
// document order: each id is placed where it first occurs, walking the
// sections in order and each item's id before its covers entries and its
// nested items. A target that names nothing occurs only as a covers entry.
func checkSplit(doc *Document) Line {
	parts := topItems(doc, "split")
	if len(parts) == 0 {
		return Line{Level: LevelShould, ID: "split_covers", Passed: true,
			Note: "there is no split: the document has no part"}
	}
	coveredBy := map[string]int{}
	for _, a := range topItems(doc, "requirements") {
		coveredBy[a.ID] = 0
	}
	faulty := map[string]bool{}
	var before []string
	for _, p := range parts {
		for _, c := range distinct(p.Covers) {
			if _, area := coveredBy[c]; area {
				coveredBy[c]++
			} else {
				faulty[c] = true
			}
		}
		if len(p.Covers) > maxAreas {
			faulty[p.ID] = true
		}
		for _, a := range p.After {
			if !slices.Contains(before, a) {
				faulty[p.ID] = true
			}
		}
		before = append(before, p.ID)
	}
	for a, n := range coveredBy {
		if n != 1 {
			faulty[a] = true
		}
	}

	var about []string
	named := map[string]bool{}
	name := func(id string) {
		if faulty[id] && !named[id] {
			named[id] = true
			about = append(about, id)
		}
	}
	for _, s := range doc.Sections {
		walkItems(s.Items, func(it *Item) {
			name(it.ID)
			for _, c := range it.Covers {
				name(c)
			}
		})
	}
	return line(LevelShould, "split_covers", about)
}

// distinct is ids without the repeats of an id, in order, so that a part
// naming an area twice still covers it once.
func distinct(ids []string) []string {
	var out []string
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// checkSuggested names every item that carries suggested, at both levels and
// in every section, parts included, in document order: what the assistant
// wrote and nobody confirmed yet.
func checkSuggested(doc *Document) Line {
	var about []string
	for _, s := range doc.Sections {
		walkItems(s.Items, func(it *Item) {
			if it.Suggested {
				about = append(about, it.ID)
			}
		})
	}
	return line(LevelShould, "nothing_suggested", about)
}

// refsOf calls f on every ref of every item, at both levels, in document
// order.
func refsOf(doc *Document, f func(Ref)) {
	for _, s := range doc.Sections {
		walkItems(s.Items, func(it *Item) {
			for _, r := range it.Refs {
				f(r)
			}
		})
	}
}

// checkRefs passes when every file, prd and adr ref names a file or
// directory in the repository, and every spec ref names a package of the
// spec root or of its archive. It names each missing target once, as the
// document writes it, in document order. A url, package or item ref is not
// its business: a url is never fetched, and an item ref is an id that
// ids_resolve looks up.
func checkRefs(doc *Document, opts CheckOptions) Line {
	packages := packageDirs(opts.SpecsDir)
	var about []string
	refsOf(doc, func(r Ref) {
		var found bool
		switch r.To {
		case "file", "prd", "adr":
			found = inRepository(opts.Root, r.Target)
		case "spec":
			found = slices.ContainsFunc(packages, func(dir string) bool { return namesPackage(r.Target, dir) })
		default:
			return
		}
		if !found && !slices.Contains(about, r.Target) {
			about = append(about, r.Target)
		}
	})
	return line(LevelShould, "refs_exist", about)
}

// inRepository says whether target, a path relative to root, names a file or
// directory in it. An absolute path, or one that leaves root through .., is
// not in the repository even when it exists: a document points into its own
// repository, and another machine's file system says nothing about it.
func inRepository(root, target string) bool {
	if filepath.IsAbs(target) {
		return false
	}
	rel := filepath.Clean(filepath.FromSlash(target))
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	_, err := os.Stat(filepath.Join(root, rel))
	return err == nil
}

// FindPackage returns the directory name of the package a spec ref's target
// names in the spec root specsDir or in its archive, by the rule the
// refs_exist line checks the ref by, and whether one does. The spec root is
// searched before the archive.
func FindPackage(specsDir, target string) (string, bool) {
	for _, dir := range packageDirs(specsDir) {
		if namesPackage(target, dir) {
			return dir, true
		}
	}
	return "", false
}

// packageDirs are the package directories of the spec root, then of its
// archive. A spec root or an archive that is not there holds no package;
// that is a missing target for a spec ref, not a failure.
func packageDirs(specsDir string) []string {
	packages, _ := afspec.ListSpecDirs(specsDir)
	archived, _ := afspec.ListSpecDirs(filepath.Join(specsDir, "archive"))
	return append(packages, archived...)
}

// namesPackage says whether a spec ref's target names the package directory
// dir: by its whole name (32_name), or by its number (32), compared without
// leading zeros so that 9 names 09_name.
func namesPackage(target, dir string) bool {
	if target == dir {
		return true
	}
	if target == "" || strings.Trim(target, "0123456789") != "" {
		return false
	}
	number, _, _ := strings.Cut(dir, "_")
	return strings.TrimLeft(target, "0") == strings.TrimLeft(number, "0")
}

// checkPackages passes when every package ref with a version names a module
// that the repository's go.mod requires at that version, compared as
// strings, and names {target}@{version} of each ref that does not, once, in
// document order. A package ref without a version is not checked. With no
// such ref, or no go.mod, there is nothing to compare and the line passes
// with a note; a go.mod that cannot be read fails it, naming go.mod.
func checkPackages(doc *Document, root string) Line {
	var refs []string
	refsOf(doc, func(r Ref) {
		if r.To == "package" && r.Version != "" {
			refs = append(refs, r.Target+"@"+r.Version)
		}
	})
	if len(refs) == 0 {
		return Line{Level: LevelShould, ID: "packages_in_manifest", Passed: true,
			Note: "packages were not checked: the document has no package ref with a version"}
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Line{Level: LevelShould, ID: "packages_in_manifest", Passed: true,
			Note: "packages were not checked: the repository has no go.mod"}
	case err != nil:
		return line(LevelShould, "packages_in_manifest", []string{"go.mod"})
	}
	required := requiredModules(data)
	var about []string
	for _, ref := range refs {
		if !required[ref] && !slices.Contains(about, ref) {
			about = append(about, ref)
		}
	}
	return line(LevelShould, "packages_in_manifest", about)
}

// docSuffix is how a document's name ends; its render's name ends in .md
// instead.
const docSuffix = ".prd.json"

// checkRender passes when the file beside the document at file, named with
// .md in place of .prd.json, holds exactly the bytes of the document's
// render. A render that is missing or differs is stale, which the line
// names by its path; it is not an error, since the spec step renders from
// the document and never reads the .md (ADR 14).
func checkRender(doc *Document, file string) Line {
	md := strings.TrimSuffix(file, docSuffix) + ".md"
	b, err := os.ReadFile(md)
	if err != nil || string(b) != Render(doc, filepath.Base(file)) {
		return line(LevelShould, "render_current", []string{md})
	}
	return line(LevelShould, "render_current", nil)
}

// walkItems calls f on each item of items and then on its nested items, in
// document order.
func walkItems(items []Item, f func(*Item)) {
	for i := range items {
		f(&items[i])
		walkItems(items[i].Items, f)
	}
}
