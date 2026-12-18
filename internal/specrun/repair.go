package specrun

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agent-fox-dev/aflib/issuex"
)

// A repair is one session that closes one defect or one untested item on a
// branch and a merge of its own.
const (
	kindRepair       = "repair"
	defaultRepairOn  = "security,data-loss,correctness,minor,untested"
	defaultRepairMax = 5
	untested         = "untested"
)

// repairKinds are what --repair-on may hold, in the order the queue takes
// them: the severities, most severe first, then untested items.
var repairKinds = append(slices.Clone(severities), untested)

// parseRepairOn reads --repair-on; the empty string is none.
func parseRepairOn(v, from string) ([]string, error) {
	out := []string{}
	if v == "" {
		return out, nil
	}
	for _, k := range strings.Split(v, ",") {
		if !slices.Contains(repairKinds, k) {
			return nil, fmt.Errorf("%s %q: %q is not something to repair; the kinds are %s, comma-separated, and '' repairs nothing",
				from, v, k, strings.Join(repairKinds, ", "))
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out, nil
}

// queued is an issue of the repair queue.
type queued struct {
	Number   int       `json:"number"`
	Title    string    `json:"title"`
	URL      string    `json:"url"`
	Severity string    `json:"severity"`
	Created  time.Time `json:"created_at"`
}

// repairQueue is what the labels give to repair: every open defect whose one
// severity is in --repair-on, and every open untested item when it holds
// untested; never an issue marked af:repair-failed, nor a security defect
// unless --repair-security allows it. Most severe first, then oldest first,
// at most --repair-max.
func repairQueue(issues []issuex.Issue, o *options) []queued {
	out := []queued{}
	for _, is := range issues {
		if is.State != "open" || slices.Contains(is.Labels, "af:repair-failed") {
			continue
		}
		kind := ""
		switch {
		case slices.Contains(is.Labels, "af:defect"):
			var sev []string
			for _, l := range is.Labels {
				if s, ok := strings.CutPrefix(l, "af:severity-"); ok {
					sev = append(sev, s)
				}
			}
			if len(sev) != 1 || (sev[0] == "security" && !o.repairSecurity) {
				continue
			}
			kind = sev[0]
		case slices.Contains(is.Labels, "af:untested"):
			kind = untested
		default:
			continue
		}
		if !slices.Contains(o.repairOn, kind) || slices.ContainsFunc(out, func(q queued) bool { return q.Number == is.Number }) {
			continue
		}
		out = append(out, queued{Number: is.Number, Title: is.Title, URL: is.HTMLURL, Severity: kind, Created: is.CreatedAt})
	}
	sortQueue(out)
	return out[:min(len(out), o.repairMax)]
}

// sortQueue orders repairs most severe first, then oldest first.
func sortQueue(q []queued) {
	slices.SortStableFunc(q, func(a, b queued) int {
		if d := slices.Index(repairKinds, a.Severity) - slices.Index(repairKinds, b.Severity); d != 0 {
			return d
		}
		if c := a.Created.Compare(b.Created); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
}

// repairSerious is --repair where the stop rule stops: the serious defects
// stop names, as stop does, are repaired instead, most severe first then
// oldest first, with no cap, and the check is made again after them. A
// security defect without --repair-security, or one whose repair already
// failed, is left to a person: the loop stops as the stop rule does, before
// any repair. It returns the stop, or nil.
func (r *run) repairSerious(specDir string, stop *Stopped) *Stopped {
	spec := r.findPackage(specDir)
	if spec == nil {
		return stop
	}
	issues, err := r.listOpen([]string{"af:defect", "af:from-" + spec.SpecID})
	if err != nil {
		stop.Reason = fmt.Sprintf("serious defects: listing the defects of %s: %v", specDir, err)
		stop.Issues = nil
		return stop
	}
	var queue []queued
	for _, is := range issues {
		i := slices.IndexFunc(stop.Issues, func(s StopIssue) bool { return s.Number == is.Number })
		if i < 0 {
			continue
		}
		sev := stop.Issues[i].Severity
		if (sev == "security" && !r.opts.repairSecurity) || slices.Contains(is.Labels, "af:repair-failed") {
			return stop
		}
		queue = append(queue, queued{Number: is.Number, Title: is.Title, URL: is.HTMLURL, Severity: sev, Created: is.CreatedAt})
	}
	sortQueue(queue)
	rest := slices.DeleteFunc(r.state.RepairQueue, func(q queued) bool {
		return slices.ContainsFunc(queue, func(s queued) bool { return s.Number == q.Number })
	})
	r.state.RepairQueue = append(queue, rest...)
	r.saveState()
	if s := r.drainQueue(); s != nil {
		return s
	}
	serious, err := r.seriousDefects(specDir)
	switch {
	case err != nil:
		stop.Reason, stop.Issues = err.Error(), nil
	case len(serious) > 0:
		stop.Issues = serious
	default:
		return nil
	}
	return stop
}

// buildQueue builds the repair queue from the forge's labels as they stand.
func (r *run) buildQueue() ([]queued, error) {
	defects, err := r.listOpen([]string{"af:defect"})
	if err != nil {
		return nil, fmt.Errorf("repair: listing the defects: %w", err)
	}
	items, err := r.listOpen([]string{"af:untested"})
	if err != nil {
		return nil, fmt.Errorf("repair: listing the untested items: %w", err)
	}
	return repairQueue(append(defects, items...), r.opts), nil
}

// drainQueue runs the repairs the state holds, in order, each issue leaving
// the queue as its step starts. It returns the stop, or nil.
func (r *run) drainQueue() *Stopped {
	for len(r.state.RepairQueue) > 0 {
		q := r.state.RepairQueue[0]
		// The issue stays in the queue, for the next start.
		if s := r.askedToStop(kindRepair, strconv.Itoa(q.Number)); s != nil {
			return s
		}
		r.state.RepairQueue = r.state.RepairQueue[1:]
		// The queue may come from an earlier run, under other flags.
		is, err := r.findIssue(q.Number)
		if err != nil {
			r.saveState()
			return &Stopped{Step: "repair-" + strconv.Itoa(q.Number), Kind: kindRepair, Subject: strconv.Itoa(q.Number), Reason: err.Error()}
		}
		if why := r.leftToAPerson(is); why != "" {
			r.saveState()
			fmt.Fprintf(r.stderr, "%s: #%d left out of the repairs: %s\n", tool, q.Number, why)
			continue
		}
		if stop := r.repair(q.Number); stop != nil {
			return stop
		}
	}
	return nil
}

// repair runs the repair step of one issue: one session told its number,
// then the step's ledger line. It returns the stop, or nil.
func (r *run) repair(issue int) *Stopped {
	earlier, _ := readLedger(r.logDir)
	subject := strconv.Itoa(issue)
	step := stepName(len(earlier)+1, kindRepair, subject)
	stop := func(reason string) *Stopped {
		if r.ctx.Err() != nil {
			reason = reasonInterrupted
		}
		return &Stopped{Step: step, Kind: kindRepair, Subject: subject, Reason: reason}
	}
	head, _ := gitOutput(r.root, "rev-parse", "HEAD")
	started := r.host.now().UTC().Truncate(time.Second)
	r.state.Running = &runningStep{Kind: kindRepair, Subject: subject, StartedAt: started.Format(time.RFC3339), Head: head, PID: os.Getpid(),
		RunID: r.runID}
	r.saveState()

	outcome := outcomeFixed
	var failedIssue *StopIssue
	o, reason := r.runSession(step, fmt.Sprintf("/af-impl --repair %d", issue))
	if reason == "" {
		outcome, failedIssue, reason = r.repairLeft(issue, head)
		if reason != reasonRepairFailed {
			reason = o.explain(reason)
		}
	}
	ended := r.host.now().UTC().Truncate(time.Second)
	line := ledgerLine{Kind: kindRepair, Subject: subject, StartedAt: started.Format(time.RFC3339), EndedAt: ended.Format(time.RFC3339),
		WallMinutes: ended.Sub(started).Minutes(), Outcome: outcome, ClaudeSessionID: o.sessionID}
	switch reason {
	case "", reasonRepairFailed:
	case reasonStalled:
		line.Outcome = outcomeStalled
	default:
		line.Outcome = outcomeStopped
	}
	r.record(line)
	fmt.Fprintf(r.stderr, "%s: %s %s in %.1f min\n", tool, step, line.Outcome, line.WallMinutes)
	if reason != "" && reason != reasonRepairFailed {
		r.releaseStep()
		return stop(reason)
	}
	r.finishStep(kindRepair, subject)
	if reason == reasonRepairFailed {
		s := stop(reason)
		s.Issues = []StopIssue{*failedIssue}
		return s
	}
	return nil
}

// The outcomes of a repair, and the reasons a repair step stops the loop.
const (
	outcomeFixed        = "fixed"
	outcomeAlreadyFixed = "already_fixed"
	outcomeFailed       = "failed"
	reasonRepairFailed  = "repair failed"
	reasonIssueOpen     = "issue neither closed nor marked failed"
	// The issue is closed and no commit since the step began names it.
	reasonNoRepairCommit = "issue closed with no commit that names it"
)

// repairLeft checks what a repair session left, from the repository and the
// forge, not from the session's account: the base branch checked out and the
// tree clean, then the issue closed with a commit since before that names it
// (fixed, or already_fixed when the merge commit's AF-Run trailer says so for
// this issue) or open and marked af:repair-failed (failed, which stops the
// loop when its severity is in --stop-on). Anything else is the reason the
// loop stops: closing an issue repairs nothing.
func (r *run) repairLeft(issue int, before string) (outcome string, failed *StopIssue, reason string) {
	switch w, err := worktreeOf(r.root); {
	case err != nil || w.branch != r.base:
		return outcomeStopped, nil, reasonNotOnBase
	case !w.clean:
		return outcomeStopped, nil, reasonDirty
	}
	is, err := r.findIssue(issue)
	if err != nil {
		return outcomeStopped, nil, err.Error()
	}
	switch {
	case is.State != "open" && !r.namedSince(issue, before):
		return outcomeStopped, nil, reasonNoRepairCommit
	case is.State != "open":
		return r.repairOutcome(issue), nil, ""
	case slices.Contains(is.Labels, "af:repair-failed"):
		if sev := severityOf(is); sev != "" && slices.Contains(r.opts.stopOn, sev) {
			return outcomeFailed, &StopIssue{Number: is.Number, URL: is.HTMLURL, Title: is.Title, Severity: sev}, reasonRepairFailed
		}
		return outcomeFailed, nil, ""
	}
	return outcomeStopped, nil, reasonIssueOpen
}

// namedSince reports whether a commit the checked-out branch gained since
// the commit before names the issue: in its message as #<number>, or in an
// AF-Run trailer as the repair's issue. A repair commits its fix, or the test
// that shows the defect is gone, and merges with that trailer; an issue
// closed with no such commit was closed, not repaired. With no commit to
// count from, nothing is named.
func (r *run) namedSince(issue int, before string) bool {
	if before == "" {
		return false
	}
	out, err := gitOutput(r.root, "log", "--format=%B%x00", before+"..HEAD")
	if err != nil {
		return false
	}
	names := issueNamer(issue)
	for _, message := range strings.Split(out, "\x00") {
		if names(message) {
			return true
		}
	}
	return false
}

// namesIssue reports whether a commit message names the issue: as #<number>,
// not part of a longer number or word, or as the repair of an AF-Run trailer.
func namesIssue(message string, issue int) bool { return issueNamer(issue)(message) }

// issueNamer is namesIssue for one issue, its pattern compiled once for
// every message it is asked about.
func issueNamer(issue int) func(message string) bool {
	ref := regexp.MustCompile(`(^|[^0-9A-Za-z_])#` + strconv.Itoa(issue) + `($|[^0-9])`)
	return func(message string) bool { return ref.MatchString(message) || repairsIssue(message, issue) }
}

// repairsIssue reports whether an AF-Run trailer of the message names the
// issue as the one it repaired.
func repairsIssue(message string, issue int) bool {
	for _, line := range strings.Split(message, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "AF-Run:")
		if !ok {
			continue
		}
		var t struct {
			Repair struct {
				Issue int `json:"issue"`
			} `json:"repair"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(value)), &t) == nil && t.Repair.Issue == issue {
			return true
		}
	}
	return false
}

// findIssue reads one issue, open or closed, from the forge.
func (r *run) findIssue(n int) (issuex.Issue, error) {
	t, err := r.forge.ReadIssue(r.ctx, issuex.IssueRef{Repo: r.repo, Number: n})
	if err != nil {
		return issuex.Issue{}, fmt.Errorf("repair: reading issue #%d: %w", n, err)
	}
	return t.Issue, nil
}

// leftToAPerson says why an issue the state queued is not repaired now, as
// the labels and the flags of this run stand: closed since, its repair
// failed, or a security defect this run may not repair. Empty when it is
// repaired.
func (r *run) leftToAPerson(is issuex.Issue) string {
	switch {
	case is.State != "open":
		return "it is closed"
	case slices.Contains(is.Labels, "af:repair-failed"):
		return "its repair failed"
	case slices.Contains(is.Labels, "af:severity-security") && !r.opts.repairSecurity:
		return "it is a security defect and --repair-security is not given"
	}
	return ""
}

// repairOutcome is already_fixed when the AF-Run trailer of the commit at the
// tip of the base branch says so for this issue, else fixed.
func (r *run) repairOutcome(issue int) string {
	value, err := gitOutput(r.root, "log", "-1", "--format=%(trailers:key=AF-Run,valueonly,unfold)", "HEAD")
	if err != nil {
		return outcomeFixed
	}
	line, _, _ := strings.Cut(strings.TrimSpace(value), "\n")
	var t struct {
		Repair struct {
			Issue   int    `json:"issue"`
			Outcome string `json:"outcome"`
		} `json:"repair"`
	}
	if json.Unmarshal([]byte(line), &t) == nil && t.Repair.Issue == issue && t.Repair.Outcome == outcomeAlreadyFixed {
		return outcomeAlreadyFixed
	}
	return outcomeFixed
}

// rerunRepair is a repair recorded as running at start: done when its issue
// is closed and a commit since it began names the issue, with a ledger line
// of outcome fixed; let go, with no line, when the issue is closed and no
// such commit exists; failed, as a repair that
// failed, when the session marked it af:repair-failed before it was
// recorded; dropped when this run may not repair it; and run again
// otherwise.
func (r *run) rerunRepair(issue int) *Stopped {
	subject := strconv.Itoa(issue)
	is, err := r.findIssue(issue)
	if err != nil {
		if s := r.askedToStop(kindRepair, subject); s != nil {
			return s
		}
		return r.repair(issue)
	}
	earlier, _ := readLedger(r.logDir)
	step := stepName(len(earlier)+1, kindRepair, subject)
	record := func(outcome string) {
		ended := r.host.now().UTC().Truncate(time.Second)
		// The repair happened in the run that started it, not in this one.
		r.record(ledgerLine{Kind: kindRepair, Subject: subject, StartedAt: r.state.Running.StartedAt,
			EndedAt: ended.Format(time.RFC3339), Outcome: outcome, ResumedFrom: r.state.Running.RunID})
		fmt.Fprintf(r.stderr, "%s: %s %s before this run, as the forge shows\n", tool, step, outcome)
		r.finishStep(kindRepair, subject)
	}
	switch {
	case is.State != "open" && !r.namedSince(issue, r.state.Running.Head):
		// Closed by someone, with nothing merged for it since the repair
		// began: it is no longer this run's to repair, and was not repaired.
		fmt.Fprintf(r.stderr, "%s: #%d is closed, and no commit since its repair began names it: it is not recorded as repaired\n", tool, issue)
		r.state.Running = nil
		r.saveState()
		return nil
	case is.State != "open":
		record(outcomeFixed)
		return nil
	case slices.Contains(is.Labels, "af:repair-failed"):
		record(outcomeFailed)
		if sev := severityOf(is); sev != "" && slices.Contains(r.opts.stopOn, sev) {
			return &Stopped{Step: step, Kind: kindRepair, Subject: subject, Reason: reasonRepairFailed,
				Issues: []StopIssue{{Number: is.Number, URL: is.HTMLURL, Title: is.Title, Severity: sev}}}
		}
		return nil
	case r.leftToAPerson(is) != "":
		fmt.Fprintf(r.stderr, "%s: #%d left out of the repairs: %s\n", tool, issue, r.leftToAPerson(is))
		r.state.Running = nil
		r.saveState()
		return nil
	}
	if s := r.askedToStop(kindRepair, subject); s != nil {
		return s
	}
	return r.repair(issue)
}

// severityOf is the issue's af:severity-* label, without its prefix; empty
// when it has none.
func severityOf(is issuex.Issue) string {
	for _, l := range is.Labels {
		if s, ok := strings.CutPrefix(l, "af:severity-"); ok {
			return s
		}
	}
	return ""
}
