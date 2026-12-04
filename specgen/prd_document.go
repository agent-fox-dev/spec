package specgen

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agent-fox-dev/agentkit-go/core"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
)

// documentNotReady refuses a PRD document whose must lines do not all pass:
// an open question handed to an unattended run is a question a model
// answers, and refusing it before the first model call costs nothing. The
// message lists each failing line with what it is about and names the specp
// call that shows the whole checklist. An input that is no document, or a
// run without a workspace to resolve the document against, is nil here.
func documentNotReady(o Options) *Failure {
	doc := o.Input.Document
	if doc == nil || o.Workspace == nil {
		return nil
	}
	root := o.Workspace.Root()
	list := prddoc.Check(doc, prddoc.CheckOptions{
		File:     o.Input.Origin,
		Root:     root,
		SpecsDir: afspec.ResolveSpecsDir(o.SpecsDir, root),
	})
	if list.Ready {
		return nil
	}
	var failing []string
	for _, l := range list.Lines {
		if l.Level == prddoc.LevelMust && !l.Passed {
			failing = append(failing, l.ID+": "+strings.Join(l.About, ", "))
		}
	}
	return failf("input", "input", "the PRD document %s is not ready to be specified: %s; run specp %s --check for its checklist",
		o.Input.Origin, strings.Join(failing, "; "), o.Input.Origin)
}

// documentInput is what a PRD document says that the phases would otherwise
// have to find again in its render, or could get wrong: the intent every PRD
// of the run keeps, the files to read first, the packages the work builds
// on, the profile, and the decisions the PRD phase may revisit. It is read
// once, before the first phase; a run on any other input has none, and every
// method of a nil one leaves the run as it would be without a document.
type documentInput struct {
	// intent is the text of the document's intent section, which every PRD
	// the run submits keeps verbatim.
	intent string
	// files are the document's file refs that name a regular file of the
	// repository, once each, in document order.
	files []RelevantFile
	// packages are the directory names of the packages its spec refs name,
	// once each, in document order.
	packages []string
	// profile is the document's profile as a package records it
	// (normalizeProfile), and hasProfile whether the document names one.
	profile    string
	hasProfile bool
	// decisions is the block naming its provisional decisions, or "".
	decisions string
	// parts are the parts of the document's split, in its order, when it has
	// at least one and every one is confirmed. A later scope's PRD phase has
	// none (forScope): its split is decided.
	parts []documentPart
}

// documentPart is one part of a PRD document's split, as the PRD phase is
// shown it and held to it.
type documentPart struct {
	// id is the part's id in the document, and name the package it becomes:
	// the id with underscores for hyphens, as the render names it.
	id, name    string
	title, text string
	// covers are the titles of the requirement items it delivers, and after
	// the ids of the parts it comes after.
	covers, after []string
}

// partsHeading heads the block that shows a document's parts to the PRD
// phase.
const partsHeading = "## The PRD document's split"

// documentParts are the parts of doc's split, in the document's order, and
// whether one of them is suggested: written by an assistant and not yet
// confirmed by the person.
func documentParts(doc *prddoc.Document) ([]documentPart, bool) {
	titles := map[string]string{}
	var items []prddoc.Item
	for _, s := range doc.Sections {
		switch s.Kind {
		case "requirements":
			for _, it := range s.Items {
				titles[it.ID] = itemName(it)
				for _, nested := range it.Items {
					titles[nested.ID] = itemName(nested)
				}
			}
		case "split":
			items = append(items, s.Items...)
		}
	}
	var parts []documentPart
	suggested := false
	for _, it := range items {
		suggested = suggested || it.Suggested
		p := documentPart{id: it.ID, name: strings.ReplaceAll(it.ID, "-", "_"), title: strings.TrimSpace(it.Title),
			text: strings.TrimSpace(it.Text), after: it.After}
		for _, c := range it.Covers {
			title, ok := titles[c]
			if !ok {
				title = c
			}
			p.covers = append(p.covers, title)
		}
		parts = append(parts, p)
	}
	return parts, suggested
}

// itemName is how an item is named to a phase: its title, or its id when it
// has none.
func itemName(it prddoc.Item) string {
	if title := strings.TrimSpace(it.Title); title != "" {
		return title
	}
	return it.ID
}

// partsBlock shows the PRD phase the parts of doc's split, in order, each as
// the package it becomes, with its text, what it covers and the parts it
// comes after, and the rule it is held to: it starts from the parts and
// accounts for every one. A split with a suggested part is not shown, since
// nobody confirmed it, and a document without parts has no block.
func partsBlock(doc *prddoc.Document) string {
	parts, suggested := documentParts(doc)
	if suggested {
		return ""
	}
	return renderParts(parts)
}

// renderParts is the block of partsBlock for parts, "" for none.
func renderParts(parts []documentPart) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + partsHeading + "\n\n")
	b.WriteString("The PRD document divides the work into these parts, in the order to implement them, each the package " +
		"named. Start your split from them: you may keep, merge, divide or reorder them where the code shows a better " +
		"cut, and you must account for every part.\n\n")
	b.WriteString("- In `recommended_split`, each scope names in `parts` the ids of the parts it delivers, and every part " +
		"is in at least one scope.\n")
	b.WriteString("- A part one scope delivers alone, in this order, is kept: its scope and package are named after it, " +
		"whatever name you give the scope.\n")
	b.WriteString("- A part you merge with another, divide over several scopes or move out of this order is changed. A " +
		"changed part needs a reason: say why in the `reason` of each scope that delivers it.\n")
	if len(parts) == 1 {
		b.WriteString("- The document has one part. Submit no `recommended_split` to keep it as one package; divide it " +
			"only with a reason.\n")
	} else {
		b.WriteString("- Submit a `recommended_split` even when you keep every part: it is how you account for them.\n")
	}
	b.WriteString("\n")
	names := map[string]string{}
	for _, p := range parts {
		names[p.id] = p.name
	}
	for i, p := range parts {
		fmt.Fprintf(&b, "%d. `%s` (part `%s`)", i+1, p.name, p.id)
		if p.title != "" {
			b.WriteString(": " + p.title)
		}
		b.WriteString("\n")
		if p.text != "" {
			b.WriteString("   " + strings.ReplaceAll(p.text, "\n", "\n   ") + "\n")
		}
		if len(p.covers) > 0 {
			b.WriteString("   Covers: " + strings.Join(p.covers, "; ") + "\n")
		}
		if len(p.after) > 0 {
			after := make([]string, len(p.after))
			for j, id := range p.after {
				name, ok := names[id]
				if !ok {
					name = strings.ReplaceAll(id, "-", "_")
				}
				after[j] = "`" + name + "`"
			}
			b.WriteString("   Comes after: " + strings.Join(after, ", ") + "\n")
		}
	}
	return b.String()
}

// readDocument is what the run's PRD document says, or nil when the input is
// no document. A file ref that names no regular file of the repository and a
// spec ref that names no package of the spec root or its archive are left
// out, each named in a warning: a relevant file must be one a phase can read,
// and a dependency on no package makes the package invalid. A spec ref to an
// archived package is left out of the dependencies without a warning.
func readDocument(o Options, specsDir string) *documentInput {
	doc := o.Input.Document
	if doc == nil {
		return nil
	}
	d := &documentInput{intent: documentIntent(doc), decisions: provisionalDecisionsBlock(doc)}
	if doc.Profile != "" {
		d.profile, d.hasProfile = normalizeProfile(doc.Profile), true
	}
	var missing, unknown []string
	for _, r := range documentRefs(doc) {
		switch r.To {
		case "file":
			target := path.Clean(r.Target)
			if slices.ContainsFunc(d.files, func(f RelevantFile) bool { return f.Path == target }) || slices.Contains(missing, target) {
				continue
			}
			if o.Workspace == nil || len(validateRelevantFiles(o.Workspace, []RelevantFile{{Path: target}})) > 0 {
				missing = append(missing, target)
				continue
			}
			why := strings.TrimSpace(r.Note)
			if why == "" {
				why = "the PRD document points at it"
			}
			d.files = append(d.files, RelevantFile{Path: target, Why: why})
		case "spec":
			dir, ok := prddoc.FindPackage(specsDir, r.Target)
			switch {
			case !ok && !slices.Contains(unknown, r.Target):
				unknown = append(unknown, r.Target)
			case ok && inSpecRoot(specsDir, dir) && !slices.Contains(d.packages, dir):
				d.packages = append(d.packages, dir)
			}
		}
	}
	d.readSplit(o, specsDir)
	if len(missing) > 0 {
		o.Run.Warn(cli.WarnRelevantFilesUnavailable, "low", "the PRD document %s points at files that are not regular files "+
			"of the repository, so they are not among the relevant files: %s", o.Input.Origin, strings.Join(missing, ", "))
	}
	if len(unknown) > 0 {
		o.Run.Warn(cli.WarnPRDSpecRefUnknown, "low", "the PRD document %s points at specs that name no package of %s or its "+
			"archive, so the package does not depend on them: %s", o.Input.Origin, specsDir, strings.Join(unknown, ", "))
	}
	return d
}

// inSpecRoot reports whether the package directory dir is in the spec root
// itself rather than in its archive. A spec ref to an archived package names
// a package, so it is no unknown ref, but that package has landed and a
// dependency must name a package of the spec root (ADR 34).
func inSpecRoot(specsDir, dir string) bool {
	info, err := os.Stat(filepath.Join(specsDir, dir))
	return err == nil && info.IsDir()
}

// readSplit takes the document's parts as the split the PRD phase starts
// from when every one is confirmed. A suggested part leaves the split out,
// named in a warning: nobody has agreed to it, so the phase splits the work
// from the prose. A split that fails the checklist's split_covers line is
// still advice the phase can repair, so it is shown, and the warning names
// what the line is about.
func (d *documentInput) readSplit(o Options, specsDir string) {
	doc := o.Input.Document
	parts, suggested := documentParts(doc)
	if suggested {
		var ids []string
		for _, s := range doc.Sections {
			if s.Kind != "split" {
				continue
			}
			for _, it := range s.Items {
				if it.Suggested {
					ids = append(ids, it.ID)
				}
			}
		}
		o.Run.Warn(cli.WarnPRDSplitSuggested, "low", "the split of the PRD document %s has parts nobody confirmed (%s), so "+
			"the work is split from the prose, not from its parts", o.Input.Origin, strings.Join(ids, ", "))
		return
	}
	if len(parts) == 0 {
		return
	}
	d.parts = parts
	root := ""
	if o.Workspace != nil {
		root = o.Workspace.Root()
	}
	list := prddoc.Check(doc, prddoc.CheckOptions{File: o.Input.Origin, Root: root, SpecsDir: specsDir})
	for _, l := range list.Lines {
		if l.ID == "split_covers" && !l.Passed {
			o.Run.Warn(cli.WarnPRDSplitIncomplete, "low", "the split of the PRD document %s does not pass the split_covers "+
				"line of its checklist (%s); its parts are where the split starts all the same", o.Input.Origin, strings.Join(l.About, ", "))
		}
	}
}

// hasParts reports whether the PRD phase starts its split from the
// document's parts.
func (d *documentInput) hasParts() bool { return d != nil && len(d.parts) > 0 }

// seedBlock is the block that shows the PRD phase the document's parts, ""
// without them.
func (d *documentInput) seedBlock() string {
	if d == nil {
		return ""
	}
	return renderParts(d.parts)
}

// forScope is what the PRD phase of a scope of a decided split is held to:
// the document without its parts, since the split they seed is decided. The
// PRD phase of the whole input, whose split is nil, is held to all of it.
func (d *documentInput) forScope(split *splitContext) *documentInput {
	if d == nil || split == nil {
		return d
	}
	cp := *d
	cp.parts = nil
	return &cp
}

// partFate is what a split does with one part: the scopes that deliver it,
// by index, whether it is kept, and the reasons those scopes give.
type partFate struct {
	scopes []int
	kept   bool
	reason string
}

// partFates is what split does with each of parts, in the parts' order. A
// part is kept when exactly one scope delivers it, that scope delivers no
// other part, and the scopes of the kept parts stand in the parts' order;
// where moved parts break that order, the most parts that keep it are kept,
// the earlier ones on a tie. Every other part is changed: merged, divided or
// moved.
func partFates(parts []documentPart, split []SplitScope) []partFate {
	index := map[string]int{}
	for i, p := range parts {
		index[p.id] = i
	}
	fates := make([]partFate, len(parts))
	delivers := make([]int, len(split))
	for j, s := range split {
		seen := map[int]bool{}
		for _, id := range s.Parts {
			i, ok := index[strings.TrimSpace(id)]
			if !ok || seen[i] {
				continue
			}
			seen[i] = true
			fates[i].scopes = append(fates[i].scopes, j)
			delivers[j]++
		}
	}
	var alone, scopes []int
	for i, f := range fates {
		if len(f.scopes) == 1 && delivers[f.scopes[0]] == 1 {
			alone, scopes = append(alone, i), append(scopes, f.scopes[0])
		}
	}
	for k, keep := range inOrder(scopes) {
		fates[alone[k]].kept = keep
	}
	for i := range fates {
		var reasons []string
		for _, j := range fates[i].scopes {
			if r := strings.TrimSpace(split[j].Reason); r != "" && !slices.Contains(reasons, r) {
				reasons = append(reasons, r)
			}
		}
		fates[i].reason = strings.Join(reasons, "; ")
	}
	return fates
}

// inOrder marks the longest run of scopes, not necessarily adjacent, that
// stands in increasing order, preferring earlier entries on a tie.
func inOrder(scopes []int) []bool {
	n := len(scopes)
	longest := make([]int, n)
	best := 0
	for i := n - 1; i >= 0; i-- {
		longest[i] = 1
		for j := i + 1; j < n; j++ {
			if scopes[j] > scopes[i] && longest[j]+1 > longest[i] {
				longest[i] = longest[j] + 1
			}
		}
		best = max(best, longest[i])
	}
	keep := make([]bool, n)
	prev := -1
	for i := 0; i < n && best > 0; i++ {
		if longest[i] == best && (prev < 0 || scopes[i] > scopes[prev]) {
			keep[i], prev = true, i
			best--
		}
	}
	return keep
}

// splitOf is the split prd makes of the document's parts: its recommended
// split, its first scope under the PRD's name, or for an undivided PRD the
// one package delivering every part.
func (d *documentInput) splitOf(prd PRD) []SplitScope {
	if len(prd.RecommendedSplit) == 0 {
		ids := make([]string, len(d.parts))
		for i, p := range d.parts {
			ids[i] = p.id
		}
		return []SplitScope{{Name: prd.SpecName, Parts: ids}}
	}
	split := slices.Clone(prd.RecommendedSplit)
	split[0].Name = prd.SpecName
	return split
}

// nameKept is prd with the scope of each kept part named after the part, in
// place of the name the phase gave it, and the PRD named after its first
// scope, which it covers. A run without parts leaves prd as it is.
func (d *documentInput) nameKept(prd PRD) PRD {
	if !d.hasParts() {
		return prd
	}
	split := d.splitOf(prd)
	for i, f := range partFates(d.parts, split) {
		if f.kept {
			split[f.scopes[0]].Name = d.parts[i].name
		}
	}
	prd.SpecName = split[0].Name
	if len(prd.RecommendedSplit) > 0 {
		prd.RecommendedSplit = split
	}
	return prd
}

// partsReport is what became of each part of the document in prd's split,
// one entry per part in the document's order, by the names of the scopes
// as they are written; nil for a run without parts. A changed part carries
// the phase's reason, which the PRD tool requires.
func (d *documentInput) partsReport(prd PRD) []PartReport {
	if !d.hasParts() {
		return nil
	}
	split := d.splitOf(prd)
	out := make([]PartReport, len(d.parts))
	for i, f := range partFates(d.parts, split) {
		r := PartReport{Part: d.parts[i].id, Outcome: PartChanged, Scopes: []string{}, Reason: f.reason}
		for _, j := range f.scopes {
			r.Scopes = append(r.Scopes, split[j].Name)
		}
		switch {
		case f.kept:
			r.Outcome, r.Reason = PartKept, ""
		case len(f.scopes) == 0:
			r.Reason = "no scope of the split delivers it"
		case r.Reason == "":
			r.Reason = "the PRD phase gave no reason"
		}
		out[i] = r
	}
	return out
}

// after are the numbers of the earlier packages of plan that the package of
// scope i must depend on: for a part that scope keeps, the packages of the
// scopes delivering each part it comes after. reserved holds the numbers
// this run reserved, by scope index, for the scopes not written before it.
func (d *documentInput) after(plan *SplitPlan, i int, reserved map[int]string) []string {
	if d == nil || len(plan.Parts) == 0 {
		return nil
	}
	index := map[string]int{}
	for j, s := range plan.Scopes {
		index[s.Name] = j
	}
	report := map[string]PartReport{}
	for _, r := range plan.Parts {
		report[r.Part] = r
	}
	var out []string
	for _, p := range d.parts {
		r, ok := report[p.id]
		if !ok || r.Outcome != PartKept || len(r.Scopes) != 1 || r.Scopes[0] != plan.Scopes[i].Name {
			continue
		}
		for _, q := range p.after {
			for _, name := range report[q].Scopes {
				j, ok := index[name]
				if !ok || j >= i {
					continue
				}
				n := plan.Scopes[j].SpecID
				if n == "" {
					n = reserved[j]
				}
				if n != "" && !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// checkParts is the PRD tool's rejection of a split that does not account
// for the document's parts, and ok when it does or the run has none: a
// document of two or more parts with no split, a scope naming a part the
// document does not have, a part in no scope, a changed part no scope gives
// a reason for, and a split whose kept parts' names would collide. A
// document of one part may be written undivided: its one package keeps it.
func checkParts(prd PRD, d *documentInput) (core.ToolResult, bool) {
	if !d.hasParts() {
		return core.ToolResult{}, true
	}
	ids := make([]string, len(d.parts))
	for i, p := range d.parts {
		ids[i] = p.id
	}
	split := prd.RecommendedSplit
	if len(split) == 0 {
		if len(d.parts) == 1 {
			return core.ToolResult{}, true
		}
		return core.ErrResult("invalid_parts", fmt.Sprintf("the PRD document splits the work into %d parts (%s), "+
			"and there is no recommended_split. Submit one that accounts for every part: each scope names in parts "+
			"the ids of the parts it delivers.", len(ids), strings.Join(ids, ", "))), false
	}
	var unknown []string
	delivered := map[string]bool{}
	for _, s := range split {
		for _, id := range s.Parts {
			id = strings.TrimSpace(id)
			if !slices.Contains(ids, id) && !slices.Contains(unknown, id) {
				unknown = append(unknown, id)
			}
			delivered[id] = true
		}
	}
	if len(unknown) > 0 {
		return core.ErrResult("invalid_parts", fmt.Sprintf("recommended_split names parts the PRD document does not "+
			"have: %s. A scope's parts are ids of the document's parts: %s.", strings.Join(unknown, ", "),
			strings.Join(ids, ", "))), false
	}
	var missing []string
	for _, id := range ids {
		if !delivered[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return core.ErrResult("invalid_parts", fmt.Sprintf("the PRD document's parts %s are in no scope of "+
			"recommended_split. Account for every part: name it in the parts of the scope that delivers it, or of "+
			"each scope, when you divide it.", strings.Join(missing, ", "))), false
	}
	var unexplained []string
	for i, f := range partFates(d.parts, split) {
		if !f.kept && f.reason == "" {
			unexplained = append(unexplained, ids[i])
		}
	}
	if len(unexplained) > 0 {
		return core.ErrResult("invalid_parts", fmt.Sprintf("the parts %s are changed: merged with another part, "+
			"divided over several scopes or moved out of the document's order, and no scope that delivers them gives "+
			"a reason. Say why in the reason of each scope that delivers a changed part.",
			strings.Join(unexplained, ", "))), false
	}
	named := d.nameKept(prd)
	if err := checkSplit(named.SpecName, named.RecommendedSplit); err != nil {
		return core.ErrResult("invalid_parts", "a kept part's scope is named after the part, and so named the "+
			"split does not hold: "+err.Error()), false
	}
	return core.ToolResult{}, true
}

// documentIntent is the text of doc's intent section, "" when it has none.
func documentIntent(doc *prddoc.Document) string {
	for _, s := range doc.Sections {
		if s.Kind == "intent" {
			return s.Text
		}
	}
	return ""
}

// documentRefs are the refs of every item of doc and of the items under it,
// in document order.
func documentRefs(doc *prddoc.Document) []prddoc.Ref {
	var refs []prddoc.Ref
	var walk func([]prddoc.Item)
	walk = func(items []prddoc.Item) {
		for _, it := range items {
			refs = append(refs, it.Refs...)
			walk(it.Items)
		}
	}
	for _, s := range doc.Sections {
		walk(s.Items)
	}
	return refs
}

// dependencies are the numbers of the packages the document points at, which
// the package's tasks must depend on.
func (d *documentInput) dependencies() []string {
	if d == nil {
		return nil
	}
	var out []string
	for _, dir := range d.packages {
		number, _, _ := strings.Cut(dir, "_")
		if !slices.Contains(out, number) {
			out = append(out, number)
		}
	}
	return out
}

// apply is prd as the package is written from it: the document's files first
// among its relevant files, each once, whatever files the phase named or left
// out, and the document's profile, when it names one, in place of the
// phase's. It is applied to every PRD a package is built from, after the
// phase and any review, so neither can take away what the document says.
func (d *documentInput) apply(prd PRD) PRD {
	if d == nil {
		return prd
	}
	if d.hasProfile {
		prd.Profile = d.profile
	}
	files := slices.Clone(d.files)
	for _, f := range prd.RelevantFiles {
		if !slices.ContainsFunc(files, func(g RelevantFile) bool { return g.Path == path.Clean(f.Path) }) {
			files = append(files, f)
		}
	}
	prd.RelevantFiles = files
	return prd
}

// block is what the PRD phase is told of the document beyond its render,
// which shows no refs: the files to read first, the packages the work builds
// on, and the decisions it may revisit. It is "" for no document.
func (d *documentInput) block() string {
	if d == nil {
		return ""
	}
	var b strings.Builder
	if len(d.files) > 0 {
		b.WriteString("\n## Files to read first\n\nThe PRD document points at these files of the repository. Read them " +
			"before the rest of the code; they are among the package's relevant files whatever you submit.\n\n")
		for _, f := range d.files {
			fmt.Fprintf(&b, "- `%s` — %s\n", f.Path, f.Why)
		}
	}
	if len(d.packages) > 0 {
		b.WriteString("\n## Packages the work builds on\n\nThe PRD document points at these packages, and the package's " +
			"tasks will depend on each of them. Say what the work takes from them.\n\n")
		for _, dir := range d.packages {
			fmt.Fprintf(&b, "- `%s`\n", dir)
		}
	}
	b.WriteString(d.decisions)
	return b.String()
}

// provisionalDecisionsBlock names the provisional decisions of doc's
// decisions section, by question and answer, as ones the PRD phase may
// revisit: the author answered them for now, and the code may show a better
// answer. It is "" when doc has none.
func provisionalDecisionsBlock(doc *prddoc.Document) string {
	var b strings.Builder
	for _, s := range doc.Sections {
		if s.Kind != "decisions" {
			continue
		}
		for _, it := range s.Items {
			if it.State != "provisional" {
				continue
			}
			entry := strings.TrimSpace(it.Text)
			if title := strings.TrimSpace(it.Title); title != "" {
				entry = strings.TrimSpace("**" + title + "** " + entry)
			}
			b.WriteString("- " + strings.ReplaceAll(entry, "\n", "\n  ") + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n## Provisional decisions\n\nThe PRD document answers these questions provisionally. Each is a decision " +
		"you may revisit where the code shows a better answer; say so under Design Decisions when you do.\n\n" + b.String()
}

// checkDocumentIntent is the PRD tool's rejection of a body whose Intent
// section is not the PRD document's intent, and ok when it is or the run has
// no document. The section is read as afspec reads it for the intent hash,
// on the body as it will be written, so the empty lines around it do not
// count. It is turned back rather than replaced: a phase that does not see
// the rule would not know that the rest of its PRD must fit that intent.
func checkDocumentIntent(body string, d *documentInput) (core.ToolResult, bool) {
	if d == nil {
		return core.ToolResult{}, true
	}
	got, err := afspec.ComputeIntentHash(normalizeBody(body))
	want, wantErr := afspec.ComputeIntentHash("## Intent\n" + d.intent + "\n")
	if err == nil && wantErr == nil && got == want {
		return core.ToolResult{}, true
	}
	return core.ErrResult("intent_not_verbatim", "the body's '## Intent' section must be the PRD document's intent, "+
		"verbatim: the package keeps the intent its author wrote, and the rest of the PRD must fit it. Write the "+
		"section's text exactly as follows, and nothing else:\n\n"+strings.TrimSpace(d.intent)), false
}

// warnDraftDocument records that the run goes on from a document its author
// has not marked ready: a draft is a warning, not a refusal, once its must
// lines pass.
func warnDraftDocument(o Options) {
	doc := o.Input.Document
	if doc == nil || doc.Status == "ready" {
		return
	}
	status := fmt.Sprintf("its status is %q", doc.Status)
	if doc.Status == "" {
		status = "it has no status"
	}
	o.Run.Warn(cli.WarnPRDStatusDraft, "low", "the PRD document %s is not marked ready (%s); the run goes on from it", o.Input.Origin, status)
}
