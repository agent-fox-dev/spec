// Command fakeclaude stands in for claude in specrun's tests. The tests build
// it once and put it first on PATH, so specrun starts it as it starts the real
// one. It appends what it was started with to the file SPECRUN_FAKE_RECORD
// names, then follows the plan the file SPECRUN_FAKE_SCRIPT names for this
// start: the events to print, what to do to the repository, and how to end.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
)

// trailer is the paragraph the merge commit of this start ends with.
var trailer string

// stream is the file specrun saves the session's stream to.
var stream string

// script is one plan per start; a start past the last uses the last. The
// implementing sessions of a package follow the runs, and its review and
// rework sessions, the reconcile and the repair sessions follow plans of
// their own, each counted apart.
type script struct {
	Runs      []run       `json:"runs"`
	Review    []run       `json:"review"`
	Rework    []run       `json:"rework"`
	Reconcile []reconcile `json:"reconcile"`
	Repair    []repair    `json:"repair"`
}

// repair is the plan of a repair session: merge a fix branch into main, with
// an AF-Run trailer naming an issue and an outcome or none; close the issue
// or mark it failed on the forge; or misbehave.
type repair struct {
	Merge   bool   `json:"merge"`
	Outcome string `json:"outcome"` // the trailer's repair.outcome; none when empty
	For     int    `json:"for"`     // the issue the trailer names; the repaired one when 0
	Close   bool   `json:"close"`
	Fail    bool   `json:"fail"`
	Stay    bool   `json:"stay_on_branch"`
	Dirty   bool   `json:"dirty"`
	Silence int    `json:"silence_s"`
	// Opens are issues the session opens, each its labels; the first is
	// its title.
	Opens [][]string `json:"opens"`
}

// reconcile is the plan of a reconcile session: what it does on the forge,
// whether it writes its report, and how it misbehaves.
type reconcile struct {
	Forge    []json.RawMessage `json:"forge"`     // actions, appended to SPECRUN_FAKE_FORGE
	NoReport bool              `json:"no_report"` // write no report
	Actions  []string          `json:"actions"`   // commit, dirty, branch: misbehave on the repository
	Silence  int               `json:"silence_s"`
}

type run struct {
	SessionID  string   `json:"session_id"`     // when set, an init event giving it comes first
	Events     int      `json:"events"`         // assistant events to print
	EventGapMS int      `json:"event_gap_ms"`   // the pause before each
	Actions    []string `json:"actions"`        // what to do to the repository, in order
	Result     *string  `json:"result"`         // the final message; none when absent
	IsError    bool     `json:"is_error"`       // the result event says the session ended in an error
	APIStatus  int      `json:"api_status"`     // the result event's api_error_status; none when 0
	Silence    int      `json:"silence_s"`      // then print nothing for this long
	Child      bool     `json:"child"`          // start a child that sleeps, recording both pids
	Detached   bool     `json:"detached_child"` // the same, the child in a process group of its own
	Exit       int      `json:"exit"`
	// Trailer is a paragraph the merge commit's message ends with.
	Trailer string `json:"trailer"`
	// Writes is the result the session writes at the path after --result: a
	// complete document of its mode with these members over it, a member
	// set to null taken out; RawResult is written as it is instead. With
	// neither, no result is written.
	Writes    map[string]any `json:"writes"`
	RawResult *string        `json:"raw_result"`
	// Findings are what a review finds, written at the path after
	// --findings when there is at least one; its result counts them.
	Findings []map[string]any `json:"findings"`
	// Tools are tool calls the session prints after its events, in the
	// shape of testdata/stream-sample.jsonl.
	Tools []tool `json:"tools"`
}

// tool is a tool call of a session: the tool, the command of a Bash call,
// and whether a subagent made it.
type tool struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Subagent bool   `json:"subagent"`
}

// printTool prints the call as the n-th tool_use event of the session.
func printTool(n int, t tool) {
	input := map[string]any{}
	if t.Command != "" {
		input["command"] = t.Command
	}
	event := map[string]any{"type": "assistant", "parent_tool_use_id": nil, "session_id": "fake",
		"message": map[string]any{"id": fmt.Sprintf("msg_fake%d", n), "type": "message", "role": "assistant", "model": "fake",
			"content": []any{map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_fake%d", n), "name": t.Name, "input": input}}}}
	if t.Subagent {
		event["parent_tool_use_id"], event["agent_id"] = "toolu_fake_agent", "fake_agent"
	}
	b, _ := json.Marshal(event)
	fmt.Println(string(b))
}

// record is one line of the record file: the start's command line, where it
// started, the branch checked out ("" when HEAD is detached) and its mode.
type record struct {
	Argv   []string `json:"argv"`
	Cwd    string   `json:"cwd"`
	WaitMS string   `json:"wait_ms"`
	Head   string   `json:"head"`
	Branch string   `json:"branch"`
	Mode   string   `json:"mode"`
	RunID  string   `json:"run_id"`
}

// The modes of a start, by its prompt.
const (
	modeImplement = "implement"
	modeReview    = "review"
	modeRework    = "rework"
	modeReconcile = "reconcile"
	modeRepair    = "repair"
)

// modeOf is the mode a prompt starts af-impl in.
func modeOf(prompt string) string {
	switch {
	case strings.HasPrefix(prompt, "/af-impl --repair "):
		return modeRepair
	case strings.HasPrefix(prompt, "/af-impl --reconcile "):
		return modeReconcile
	case strings.Contains(prompt, " --review"):
		return modeReview
	case strings.Contains(prompt, " --rework "):
		return modeRework
	}
	return modeImplement
}

// startRecord is the record of this start.
func startRecord(cwd, prompt string) record {
	return record{Argv: os.Args[1:], Cwd: cwd, WaitMS: os.Getenv("CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS"),
		Head: gitOut("rev-parse", "HEAD"), Branch: gitOut("branch", "--show-current"), Mode: modeOf(prompt),
		RunID: os.Getenv("SPECRUN_RUN_ID")}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println("2.1.322 (Claude Code)")
		return
	}
	cwd, _ := os.Getwd()
	prompt := ""
	if len(os.Args) > 2 {
		prompt = os.Args[2]
	}
	mode := modeOf(prompt)
	// The starts of this mode before this one choose its plan.
	starts := countMode(os.Getenv("SPECRUN_FAKE_RECORD"), mode)
	appendJSON(os.Getenv("SPECRUN_FAKE_RECORD"), startRecord(cwd, prompt))
	switch mode {
	case modeRepair:
		repairSession(prompt)
		return
	case modeReconcile:
		reconcileSession(prompt)
		return
	}

	r := plan(mode, starts)
	if r.SessionID != "" {
		fmt.Printf(`{"type":"system","subtype":"init","session_id":%q}`+"\n", r.SessionID)
	}
	for i := range r.Events {
		time.Sleep(time.Duration(r.EventGapMS) * time.Millisecond)
		fmt.Printf(`{"type":"assistant","n":%d}`+"\n", i+1)
	}
	for i, t := range r.Tools {
		printTool(i+1, t)
	}
	// The child starts before the actions, so that its pids are recorded
	// before a slow action can outlast a test's stall.
	if r.Child || r.Detached {
		child := exec.Command("sleep", "60")
		child.Stdout = os.Stdout
		detach(child, r.Detached)
		if err := child.Start(); err == nil {
			appendLine(os.Getenv("SPECRUN_FAKE_PIDS"), fmt.Sprintf("%d %d", os.Getpid(), child.Process.Pid))
		}
	}
	fields := strings.Fields(prompt)
	specDir := ""
	if len(fields) > 1 {
		specDir = fields[1]
	}
	trailer = r.Trailer
	if result := after(fields, "--result"); result != "" {
		// specrun saves the stream of the session named for its result
		// beside it: <name>-result.json, <name>.jsonl.
		stream = strings.TrimSuffix(result, "-result.json") + ".jsonl"
	}
	for _, a := range r.Actions {
		act(a, specDir)
	}
	if path := after(fields, "--findings"); path != "" && len(r.Findings) > 0 {
		writeJSON(path, r.Findings)
	}
	if path := after(fields, "--result"); path != "" {
		switch {
		case r.RawResult != nil:
			_ = os.WriteFile(path, []byte(*r.RawResult), 0o644)
		case r.Writes != nil:
			writeJSON(path, resultOf(mode, specDir, fields, r))
		}
	}
	if r.Silence > 0 {
		time.Sleep(time.Duration(r.Silence) * time.Second)
	}
	if r.Result != nil {
		ev := map[string]any{"type": "result", "result": *r.Result, "is_error": r.IsError}
		if r.APIStatus != 0 {
			ev["api_error_status"] = r.APIStatus
		}
		b, _ := json.Marshal(ev)
		fmt.Println(string(b))
	}
	os.Exit(r.Exit)
}

// plan is the plan of the start of the mode that follows starts of it. A
// review with no plan writes a clean result.
func plan(mode string, starts int) run {
	var s script
	if b, err := os.ReadFile(os.Getenv("SPECRUN_FAKE_SCRIPT")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	plans := s.Runs
	switch mode {
	case modeReview:
		plans = s.Review
		if len(plans) == 0 {
			return run{Events: 1, Writes: map[string]any{}, Result: ptr("reviewed")}
		}
	case modeRework:
		plans = s.Rework
	}
	if len(plans) == 0 {
		return run{}
	}
	return plans[min(starts, len(plans)-1)]
}

func ptr(s string) *string { return &s }

// after is the field that follows flag, "" when there is none.
func after(fields []string, flag string) string {
	for i, f := range fields {
		if f == flag && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

// resultOf is the result of a session of the mode that followed the plan: a
// complete document of the mode, as af-impl writes it, with the plan's
// members over it. The branch, the commit and whether it is pushed are read
// from the repository as the session leaves it.
func resultOf(mode, specDir string, fields []string, r run) map[string]any {
	head := gitOut("rev-parse", "HEAD")
	branch := gitOut("branch", "--show-current")
	doc := map[string]any{"skill": "af-impl", "branch": branch, "head": head,
		"pushed": branch != "" && gitOut("ls-remote", "origin", "refs/heads/"+branch) != "" &&
			strings.Fields(gitOut("ls-remote", "origin", "refs/heads/"+branch))[0] == head}
	if spec, err := afspec.LoadSpec(specDir); err == nil {
		profile := spec.Profile
		if profile == "" {
			profile = "full"
		}
		doc["package"] = map[string]any{"spec_dir": specDir, "spec_id": spec.SpecID, "spec_name": spec.SpecName,
			"title": spec.Title, "status": spec.Status, "profile": profile}
	}
	switch mode {
	case modeImplement:
		doc["mode"], doc["outcome"] = "no_merge", "complete"
		var tasks []any
		if spec, err := afspec.LoadSpec(specDir); err == nil {
			for _, t := range spec.Plan() {
				entry := map[string]any{"number": t.Id, "outcome": string(t.State)}
				if t.State == afspec.TaskStateDone {
					entry["commit"], entry["verdict"] = head, "pass"
				}
				tasks = append(tasks, entry)
			}
		}
		doc["tasks"], doc["deviations"], doc["open_items"] = tasks, []any{}, []any{}
		doc["summary"] = "## Tasks\n\n1. done\n"
		doc["run"] = map[string]any{"gate": map[string]any{"full": map[string]any{"runs": 0, "seconds": 0, "reused": 0},
			"task": map[string]any{"runs": 0, "seconds": 0, "reused": 0}, "baseline_full_seconds": 0, "last_full_seconds": 0},
			"open_items": map[string]any{"opened": map[string]any{}, "closed": map[string]any{}, "passed_on": map[string]any{}, "reclassified": map[string]any{}}}
	case modeReview:
		binding, other := 0, 0
		for _, f := range r.Findings {
			if f["binding"] == true {
				binding++
			} else {
				other++
			}
		}
		doc["mode"], doc["outcome"] = "review", "clean"
		if binding > 0 {
			doc["outcome"] = "findings"
		}
		doc["base"] = after(fields, "--base")
		doc["findings"] = map[string]any{"binding": binding, "other": other}
		doc["discrimination"] = map[string]any{"read": 0, "of": 0}
	case modeRework:
		doc["mode"], doc["outcome"] = "rework", "reworked"
		var replies []any
		if b, err := os.ReadFile(after(fields, "--rework")); err == nil {
			var in []map[string]any
			_ = json.Unmarshal(b, &in)
			for _, f := range in {
				replies = append(replies, map[string]any{"id": f["id"], "action": "fixed", "text": "fixed", "commit": head})
			}
		}
		doc["replies"], doc["open_items"] = replies, []any{}
	}
	for k, v := range r.Writes {
		if v == nil {
			delete(doc, k)
			continue
		}
		doc[k] = v
	}
	return doc
}

func writeJSON(path string, v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	_ = os.WriteFile(path, append(b, '\n'), 0o644)
}

// countMode counts the starts of the mode in the record file.
func countMode(path, mode string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var rec record
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Mode == mode {
			n++
		}
	}
	return n
}

// act does one thing to the repository, for the package in specDir.
func act(action, specDir string) {
	spec, _ := afspec.LoadSpec(specDir)
	branch := ""
	if spec != nil {
		branch = "feature/" + spec.SpecID + "-" + spec.SpecName
	}
	switch action {
	case "delete_stream":
		_ = os.Remove(stream)
	case "branch":
		git("switch", "-q", "-c", branch)
	case "checkout":
		git("switch", "-q", branch)
	case "done", "done_one", "leave_pending":
		var ids []int
		for i, t := range spec.Plan() {
			if action == "done_one" && i > 0 || action == "leave_pending" && i == 0 {
				continue
			}
			ids = append(ids, t.Id)
		}
		spec.Progress = spec.CompleteTaskStates(ids)
		if err := spec.SaveProgress(specDir); err != nil {
			fmt.Fprintln(os.Stderr, "fakeclaude:", err)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "feat: "+action+" "+specDir)
	case "drop", "drop_one", "drop:2":
		// Every task dropped, or the first one dropped and the rest done.
		plan := spec.Plan()
		var rest []int
		for i, t := range plan {
			if action == "drop_one" && i > 0 || action == "drop:2" && t.Id != 2 {
				rest = append(rest, t.Id)
				continue
			}
			if progress, err := spec.TransitionTask(t.Id, string(afspec.TaskStateDropped)); err == nil {
				spec.Progress = progress
			} else {
				fmt.Fprintln(os.Stderr, "fakeclaude:", err)
			}
		}
		if len(rest) > 0 {
			spec.Progress = spec.CompleteTaskStates(rest)
		}
		if err := spec.SaveProgress(specDir); err != nil {
			fmt.Fprintln(os.Stderr, "fakeclaude:", err)
		}
		git("add", "-A")
		git("commit", "-q", "-m", "feat: "+action+" "+specDir)
	case "merge":
		git("switch", "-q", "main")
		args := []string{"merge", "-q", "--no-ff", "-m", "Merge " + branch}
		if trailer != "" {
			args = append(args, "-m", trailer)
		}
		git(append(args, branch)...)
	case "land":
		act("branch", specDir)
		act("done", specDir)
		act("merge", specDir)
	case "dirty":
		_ = os.WriteFile("stray.txt", []byte("stray"), 0o644)
	case "push":
		// The branch checked out, as af-impl pushes its work branch.
		git("push", "-q", "-u", "origin", "HEAD")
	case "commit":
		// A commit of a file of its own on the branch checked out.
		name := fmt.Sprintf("work-%d.txt", time.Now().UnixNano())
		_ = os.WriteFile(name, []byte("work"), 0o644)
		git("add", "-A")
		git("commit", "-q", "-m", "work on "+specDir)
	case "amend":
		// The tip rewritten here and not pushed, as a rebase leaves it.
		git("commit", "-q", "--amend", "--allow-empty", "-m", "rewritten on "+specDir)
	case "switch_main":
		git("switch", "-q", "main")
	case "rewrite_base":
		// What a person working beside the session may do: main replaced by
		// a commit of its own, with no parent, written straight to the ref.
		id := gitOut("-c", "user.name=Someone", "-c", "user.email=someone@example.com", "commit-tree", gitOut("mktree"), "-m", "x")
		git("update-ref", "refs/heads/main", id)
	case "copy_state":
		matches, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_STATE_HOME"), "agent-fox", "specrun", "*.json"))
		for _, m := range matches {
			if b, err := os.ReadFile(m); err == nil {
				_ = os.WriteFile(os.Getenv("SPECRUN_FAKE_STATE_COPY"), b, 0o644)
			}
		}
	default:
		// What only an implementer with the real tools does is a script of
		// the test's own, run with the package's directory.
		if script, ok := strings.CutPrefix(action, "script:"); ok {
			cmd := exec.Command("sh", script, specDir)
			cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "fakeclaude:", script, err)
			}
		}
	}
}

func git(args ...string) {
	cmd := exec.Command("git", append([]string{"-c", "user.name=Fake Claude", "-c", "user.email=fake@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	_ = cmd.Run()
}

func gitOut(args ...string) string {
	out, _ := exec.Command("git", args...).Output()
	return strings.TrimSpace(string(out))
}

func appendJSON(path string, v any) {
	b, _ := json.Marshal(v)
	appendLine(path, string(b))
}

func appendLine(path, line string) {
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}

// reconcileSession follows the reconcile plan for this start: the forge
// actions, the report at the path the prompt names, and any misbehaviour.
func reconcileSession(prompt string) {
	fields := strings.Fields(prompt)
	report := ""
	for i, f := range fields {
		if f == "--report" && i+1 < len(fields) {
			report = fields[i+1]
		}
	}
	var p reconcile
	if b, err := os.ReadFile(os.Getenv("SPECRUN_FAKE_SCRIPT")); err == nil {
		var s script
		if json.Unmarshal(b, &s) == nil && len(s.Reconcile) > 0 {
			p = s.Reconcile[min(countPrompts(os.Getenv("SPECRUN_FAKE_RECORD"), "/af-impl --reconcile ")-1, len(s.Reconcile)-1)]
		}
	}
	fmt.Println(`{"type":"assistant","n":1}`)
	for _, a := range p.Forge {
		appendLine(os.Getenv("SPECRUN_FAKE_FORGE"), string(a))
	}
	for _, a := range p.Actions {
		switch a {
		case "commit":
			_ = os.WriteFile("reconciled.txt", []byte("x"), 0o644)
			git("add", "-A")
			git("commit", "-q", "-m", "reconcile changed code")
		case "dirty":
			_ = os.WriteFile("stray.txt", []byte("x"), 0o644)
		case "branch":
			git("switch", "-q", "-c", "elsewhere")
		}
	}
	if !p.NoReport && report != "" {
		_ = os.WriteFile(report, []byte("# Reconcile\n\nNothing to report.\n"), 0o644)
	}
	time.Sleep(time.Duration(p.Silence) * time.Second)
	fmt.Println(`{"type":"result","result":"reconciled"}`)
}

// countPrompts counts the sessions in the record file whose prompt starts
// with prefix.
func countPrompts(path, prefix string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return strings.Count(string(b), prefix)
}

// repairSession follows the repair plan for this start.
func repairSession(prompt string) {
	issue, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(prompt, "/af-impl --repair ")))
	var p repair
	if b, err := os.ReadFile(os.Getenv("SPECRUN_FAKE_SCRIPT")); err == nil {
		var s script
		if json.Unmarshal(b, &s) == nil && len(s.Repair) > 0 {
			p = s.Repair[min(countPrompts(os.Getenv("SPECRUN_FAKE_RECORD"), "/af-impl --repair ")-1, len(s.Repair)-1)]
		}
	}
	fmt.Println(`{"type":"assistant","n":1}`)
	branch := fmt.Sprintf("fix/%d-x", issue)
	if p.Merge || p.Stay {
		git("switch", "-q", "-c", branch)
		_ = os.WriteFile(fmt.Sprintf("fix-%d.txt", issue), []byte("fixed"), 0o644)
		git("add", "-A")
		git("commit", "-q", "-m", fmt.Sprintf("fix: #%d", issue))
	}
	if p.Merge {
		git("switch", "-q", "main")
		args := []string{"merge", "-q", "--no-ff", "-m", "Merge " + branch}
		if p.Outcome != "" {
			n := p.For
			if n == 0 {
				n = issue
			}
			args = append(args, "-m", fmt.Sprintf(`AF-Run: {"repair":{"issue":%d,"outcome":%q}}`, n, p.Outcome))
		}
		git(append(args, branch)...)
	}
	if p.Close {
		appendLine(os.Getenv("SPECRUN_FAKE_FORGE"), fmt.Sprintf(`{"op":"close","issue":%d}`, issue))
	}
	if p.Fail {
		appendLine(os.Getenv("SPECRUN_FAKE_FORGE"), fmt.Sprintf(`{"op":"add_labels","issue":%d,"labels":["af:repair-failed"]}`, issue))
	}
	for _, o := range p.Opens {
		b, _ := json.Marshal(map[string]any{"op": "open", "title": o[0], "labels": o[1:]})
		appendLine(os.Getenv("SPECRUN_FAKE_FORGE"), string(b))
	}
	if p.Dirty {
		_ = os.WriteFile("stray.txt", []byte("x"), 0o644)
	}
	time.Sleep(time.Duration(p.Silence) * time.Second)
	fmt.Println(`{"type":"result","result":"repaired"}`)
}
