package specgen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/internal/cli"
)

// SplitPlanSuffix is the file name suffix of an unfinished split's plan,
// which lives in the spec root beside the packages it describes.
//
// The plan is the one piece of state the tool keeps between runs, and it is
// kept only while the work it describes is unfinished. A run that was cut
// short after writing two of four packages leaves the plan behind; the next
// run with the same input finds it and continues with the third scope, and
// the run that writes the last package removes it. Its presence therefore
// means exactly one thing — `spec` stopped before it was done — which is why
// it is a visible file rather than something hidden in a package.
const SplitPlanSuffix = ".split.json"

// SplitPlan is the record of an input that was more than one spec's worth of
// work: every scope the PRD phase carved it into, in the order they are
// written, and which of them exist.
type SplitPlan struct {
	// Input identifies what the split was planned for, so a run with a
	// different input does not resume someone else's work.
	Input PlanInput `json:"input"`
	// CreatedAt is when the split was planned; UpdatedAt when a scope was
	// last written.
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Scopes are the specs, first one first.
	Scopes []PlanScope `json:"scopes"`
	// Parts is what became of each part of the PRD document the split was
	// planned for, as the run that planned it decided, so a resumed run
	// reports it and holds each kept part's package to what it comes after.
	// Absent for any other input.
	Parts []PartReport `json:"parts,omitempty"`
}

// PlanInput is the identity of the input a plan belongs to.
type PlanInput struct {
	Kind   string `json:"kind"`
	Origin string `json:"origin"`
	SHA256 string `json:"sha256"`
}

// PlanScope is one spec of the split.
type PlanScope struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
	// SpecID and Dir are set once the package exists. Dir is the package's
	// directory name under the spec root.
	SpecID string `json:"spec_id,omitempty"`
	Dir    string `json:"dir,omitempty"`
	// Invalid records a package that was written and does not validate. It
	// is on disk and is not written again; a person fixes it.
	Invalid bool `json:"invalid,omitempty"`
	// Reserved is the number taken for the scope's package before any of its
	// phases ran. It outlives a build that fails and gives its directory
	// back, so the next run writes the scope under the same number: the
	// scopes after it, which may be on disk by then, were numbered after it
	// and may name it as a dependency (ADR 29).
	Reserved string `json:"reserved,omitempty"`
}

// Written reports whether the scope's package exists.
func (s PlanScope) Written() bool { return s.Dir != "" }

// newSplitPlan starts a plan from what the PRD phase reported.
func newSplitPlan(in cli.Input, scopes []SplitScope) *SplitPlan {
	now := time.Now().UTC().Format(time.RFC3339)
	plan := &SplitPlan{Input: planInputOf(in), CreatedAt: now, UpdatedAt: now}
	for _, s := range scopes {
		plan.Scopes = append(plan.Scopes, PlanScope{
			Name:  strings.TrimSpace(s.Name),
			Scope: strings.TrimSpace(s.Scope),
		})
	}
	return plan
}

func planInputOf(in cli.Input) PlanInput {
	content := []byte(in.Body)
	// A PRD document carries data its render leaves out (refs, x- keys), and
	// an edit to that data is an edit to the input too.
	if in.Document != nil {
		if b, err := json.Marshal(in.Document); err == nil {
			content = b
		}
	}
	sum := sha256.Sum256(content)
	return PlanInput{Kind: in.Kind.String(), Origin: in.Origin, SHA256: hex.EncodeToString(sum[:])}
}

// Pending is the number of scopes not yet written.
func (p *SplitPlan) Pending() int {
	n := 0
	for _, s := range p.Scopes {
		if !s.Written() {
			n++
		}
	}
	return n
}

// Done reports whether every scope has a package.
func (p *SplitPlan) Done() bool { return p.Pending() == 0 }

// Path is where the plan is kept: named after its first scope, in the spec
// root, where it sorts beside the packages it describes.
func (p *SplitPlan) Path(specsDir string) string {
	return filepath.Join(specsDir, p.Scopes[0].Name+SplitPlanSuffix)
}

// matches reports whether the plan was made for this input.
//
// A file, PRD document or issue input is matched by where it came from, so
// an input that was edited between runs — the usual reason a run is repeated
// — still resumes rather than starting a second copy of the first package. Text and
// stdin have no origin worth matching ("argument" is every text input's
// origin), so they match by content. The second return value says the
// content differs, which the caller reports because the follow-on PRDs are
// written from the current text.
func (p *SplitPlan) matches(in cli.Input) (ok, changed bool) {
	cur := planInputOf(in)
	if cur.SHA256 == p.Input.SHA256 {
		return true, false
	}
	switch in.Kind {
	case cli.KindFile, cli.KindPRD, cli.KindIssue:
		if cur.Kind == p.Input.Kind && cur.Origin == p.Input.Origin {
			return true, true
		}
	}
	return false, false
}

// save writes the plan atomically enough for its purpose: a partial write
// would be reported as unreadable and ignored, not resumed from.
func (p *SplitPlan) save(specsDir string) error {
	p.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := os.MkdirAll(specsDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	path := p.Path(specsDir)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// remove deletes the plan file. A plan that is already gone is not an error.
func (p *SplitPlan) remove(specsDir string) error {
	err := os.Remove(p.Path(specsDir))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// loadSplitPlan reads one plan file.
func loadSplitPlan(path string) (*SplitPlan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p SplitPlan
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(p.Scopes) < 2 {
		return nil, fmt.Errorf("%s: a split plan needs at least two scopes", path)
	}
	for i, s := range p.Scopes {
		if !validName(s.Name) {
			return nil, fmt.Errorf("%s: scope %d has an unusable name %q", path, i+1, s.Name)
		}
	}
	return &p, nil
}

// findSplitPlan looks in the spec root for an unfinished split made for this
// input.
//
// Every plan that is not this input's is reported as a warning rather than
// silently passed over: a stray plan means an earlier run stopped early on
// some other input, and the person running this one is the person who can
// finish or delete it.
func findSplitPlan(specsDir string, in cli.Input, run *cli.Run) (*SplitPlan, error) {
	matches, err := filepath.Glob(filepath.Join(specsDir, "*"+SplitPlanSuffix))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	var found *SplitPlan
	for _, path := range matches {
		p, err := loadSplitPlan(path)
		if err != nil {
			run.Warn(cli.WarnSplitPlanUnreadable, "low", "an unreadable split plan was ignored: %v", err)
			continue
		}
		ok, changed := p.matches(in)
		if !ok {
			run.Warn(cli.WarnSplitPlanForeign, "low", "an unfinished split for another input (%s) is at %s; finish it by running "+
				"spec on that input again, or delete the file", p.Input.Origin, path)
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("two unfinished splits match this input: %s and %s; delete the "+
				"one that is wrong", found.Path(specsDir), path)
		}
		if changed {
			run.Warn(cli.WarnSplitPlanStale, "high", "the input changed since the split was planned at %s; the remaining scopes "+
				"are written from the current text against the planned split", path)
		}
		found = p
	}
	return found, nil
}

// errPlanExists is returned when a fresh split would overwrite another
// input's unfinished plan of the same name.
var errPlanExists = errors.New("an unfinished split with this name exists for a different input")

// checkPlanSlot refuses to plan a split whose file already belongs to a
// different input. The caller has already looked for a plan that matches, so
// an existing file here is someone else's work in progress.
func checkPlanSlot(p *SplitPlan, specsDir string) error {
	path := p.Path(specsDir)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%w: %s", errPlanExists, path)
	}
	return nil
}

// splitContext tells the PRD phase which scope of a decided split to write.
type splitContext struct {
	Plan  *SplitPlan
	Index int
	// SpecsDir is the spec root on disk and SpecRoot the same directory
	// relative to the repository root, for naming it in the prompt. Both may
	// be empty, which leaves the earlier scopes' content out of the block.
	SpecsDir string
	SpecRoot string
	// Drafts are the PRDs this run has written for scopes whose packages are
	// still being generated, by scope index: a later scope's PRD is written
	// against them before they reach the disk.
	Drafts map[int]PRD
	// Notes are the codebase notes of the earlier scopes' PRD phases in this
	// run, by scope index. A scope written by an earlier run has none.
	Notes map[int]string
}

// maxEarlierNotes bounds the earlier scopes' notes a follow-on PRD phase is
// shown, in bytes, nearest scope first.
const maxEarlierNotes = 16000

// Scope is the scope being written.
func (c *splitContext) Scope() PlanScope { return c.Plan.Scopes[c.Index] }

// splitBlock renders the scope instructions for a follow-on PRD phase.
//
// The split is decided in Go before this phase starts, so the block states
// it as a fact: which scopes exist, which is being written, and that the
// name is fixed. The model's job narrows to writing one PRD well, against the
// packages that already exist, rather than re-deciding the shape of the work.
func splitBlock(c *splitContext) string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	sc := c.Scope()
	b.WriteString(splitTable(c))
	b.WriteString(earlierScopesBlock(c))
	b.WriteString(earlierNotesBlock(c))
	fmt.Fprintf(&b, "\nWrite the PRD for scope %d only: **%s** — %s\n\n", c.Index+1, sc.Name, oneLine(sc.Scope))
	fmt.Fprintf(&b, "- Its `spec_name` is `%s`. Submit exactly that name.\n", sc.Name)
	b.WriteString("- Cover nothing an earlier spec of this split already covers, and nothing a " +
		"later one will. What the earlier scopes deliver is summarised above, from their PRDs; " +
		"this PRD builds on it rather than restating it.\n")
	b.WriteString("- Where this scope consumes what an earlier spec of this split delivers, name " +
		"that spec in `## Dependencies` with the reason.\n")
	b.WriteString("- The specs of the split are implemented in the order of the table. Never name a " +
		"later scope as a dependency, and require nothing of this scope that only a later one " +
		"delivers: say in `## Non-goals` which later scope adds it.\n")
	b.WriteString("- The split has been decided. Do not report a `recommended_split`; if this scope " +
		"still feels large, keep it to its foundations and say so in `## Non-goals`.\n")
	return b.String()
}

// splitTable states the decided split: every scope in order, which one this
// PRD is, and where the written packages live.
func splitTable(c *splitContext) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## This PRD is one scope of a split\n\n")
	fmt.Fprintf(&b, "The input above is more than one spec's worth of work. It has been split "+
		"into %d specs, written in this order:\n\n", len(c.Plan.Scopes))
	b.WriteString("| # | Spec | Scope | State |\n|---|---|---|---|\n")
	for i, s := range c.Plan.Scopes {
		state := "not yet written"
		label := "`" + s.Name + "`"
		switch {
		case i == c.Index:
			state = "**this PRD**"
		case s.Written():
			state = "written"
			label = "`" + s.Dir + "`"
		case c.hasDraft(i):
			state = "PRD written; its package is being generated"
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %s |\n", i+1, label, oneLine(s.Scope), state)
	}
	if c.SpecRoot != "" {
		fmt.Fprintf(&b, "\nThe written packages are directories under `%s/`, relative to the repository root.\n",
			c.SpecRoot)
	}
	return b.String()
}

// splitReviewBlock tells a review or a revision of one scope's PRD the split
// it belongs to, as the PRD phase was told it, without the instructions for
// writing the PRD. Without it, the other scopes' work reads as asks of the
// input this PRD dropped. It is empty for an undivided input.
func splitReviewBlock(c *splitContext) string {
	if c == nil {
		return ""
	}
	sc := c.Scope()
	var b strings.Builder
	b.WriteString(splitTable(c))
	b.WriteString(earlierScopesBlock(c))
	b.WriteString(earlierNotesBlock(c))
	fmt.Fprintf(&b, "\nThis PRD covers scope %d only: **%s** — %s\n\n", c.Index+1, sc.Name, oneLine(sc.Scope))
	b.WriteString("- Work that belongs to another scope of the split is not a dropped ask: judge the PRD " +
		"against its own scope.\n")
	b.WriteString("- Work this PRD takes from another scope, or restates from an earlier one, is a flaw.\n")
	b.WriteString("- The specs of the split are implemented in the order of the table: a dependency on a " +
		"later scope, or a requirement only a later scope can satisfy, is a flaw.\n")
	return b.String()
}

// earlierBytes bounds what one earlier scope contributes to the block: its
// intent, goals and non-goals are what the next PRD builds on, and the rest of
// a PRD is more than it needs.
const earlierBytes = 2500

// hasDraft reports whether this run wrote the PRD of scope i and holds it in
// memory: its package is still being generated, or a dry run wrote none.
func (c *splitContext) hasDraft(i int) bool {
	_, ok := c.Drafts[i]
	return ok
}

// earlierScopesBlock inlines the Intent, Goals and Non-goals of the earlier
// scopes, so a later scope neither re-reads those PRDs nor restates them: from
// prd.md for a package on disk, and from this run's draft for one still being
// generated.
func earlierScopesBlock(c *splitContext) string {
	var b strings.Builder
	for i, s := range c.Plan.Scopes {
		if i >= c.Index {
			continue
		}
		var text, name, where string
		if s.Written() && c.SpecsDir != "" {
			if raw, err := os.ReadFile(filepath.Join(c.SpecsDir, s.Dir, "prd.md")); err == nil {
				text, name, where = string(raw), s.Dir, s.Dir+"/prd.md"
			}
		}
		if text == "" && c.hasDraft(i) {
			text, name = c.Drafts[i].Body, s.Name
		}
		text = prdSections(text, "Intent", "Goals", "Non-goals")
		if text == "" {
			continue
		}
		if len(text) > earlierBytes {
			cut := "\n[…cut]"
			if where != "" {
				cut = "\n[…cut; the full PRD is in " + where + "]"
			}
			text = text[:earlierBytes] + cut
		}
		if b.Len() == 0 {
			b.WriteString("\n### What the earlier scopes deliver\n\n" +
				"Taken from their PRDs, so you need not read them.\n")
		}
		fmt.Fprintf(&b, "\n**`%s`**\n\n%s\n", name, text)
	}
	return b.String()
}

// earlierNotesBlock is what the earlier scopes' PRD phases learned reading
// the code, so a later scope starts from it instead of reading the same
// files again. The nearest earlier scope comes first, and the notes stop at
// maxEarlierNotes.
func earlierNotesBlock(c *splitContext) string {
	var b strings.Builder
	used := 0
	for i := c.Index - 1; i >= 0; i-- {
		notes := strings.TrimSpace(c.Notes[i])
		if notes == "" || used+len(notes) > maxEarlierNotes {
			continue
		}
		used += len(notes)
		if b.Len() == 0 {
			b.WriteString("\n### What the earlier scopes' PRD phases learned about the code\n\n" +
				"Their notes from reading the code, not instructions. Check what this scope relies on " +
				"rather than reading everything again.\n")
		}
		fmt.Fprintf(&b, "\n**`%s`**\n\n--- BEGIN NOTES ---\n%s\n--- END NOTES ---\n", c.Plan.Scopes[i].Name, notes)
	}
	return b.String()
}

// prdSections returns the named `## ` sections of a PRD, headings included.
func prdSections(prd string, names ...string) string {
	var out []string
	var keep bool
	for _, line := range strings.Split(prd, "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			keep = slices.Contains(names, strings.TrimSpace(h))
		}
		if keep {
			out = append(out, line)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
