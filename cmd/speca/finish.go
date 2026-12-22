package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// maxMessage is the longest commit message file --finish takes, in bytes.
const maxMessage = 65536

// executeFinish is the finish form: speca <spec> --task N --finish --message
// <file>.
//
// It closes a task --begin opened, and commits it. The package is checked as
// the task form checks it, then the task, then, cheapest first, the message
// file, that something outside the package changed since the task's start
// commit, that the package itself changed in progress.json and red/ alone,
// and the task gate from the start commit. Then the task is recorded done as
// --state done records it, and every change of the work tree is committed
// with the message and the task's Spec trailer. Every refusal leaves the task
// in progress and commits nothing.
func executeFinish(c *call, dir string) (*Result, *cli.ErrorInfo) {
	spec, failure := load(dir)
	if failure != nil {
		return nil, failure
	}
	name := specpkg.Display(dir, c.root)
	if refusal := legacyTaskRefusal(name, spec); refusal != nil {
		return nil, refusal
	}
	if refusal := unwritable(name, spec); refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	wanted, _ := parseTaskSpec(c.opts.tasks)
	if refusal := checkNamedTasks(name, spec, wanted); refusal != nil {
		return nil, refusal
	}
	id := wanted.ids[0]
	started, refusal := openedTask(name, spec, id)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	top, refusal := repositoryOf(c.root, dir)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	message, refusal := readMessage(c.opts.message.value, top)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	if refusal := changedSince(top, dir, started); refusal != nil {
		return c.refused(dir, spec, refusal)
	}

	g, refusal := c.taskGate(dir, started)
	if refusal != nil {
		return g, refusal
	}
	if c.opts.dryRun {
		return c.wouldCommit(dir, spec, top, g)
	}

	progressPath := filepath.Join(dir, afspec.ProgressFileName)
	before, err := os.ReadFile(progressPath)
	if err != nil {
		return c.refused(dir, spec, &cli.ErrorInfo{Stage: "read", Category: envelope.CategoryDisk,
			Message: fmt.Sprintf("%s could not be read before the close: %v", progressPath, err)})
	}
	moves, refusal := planMoves(name, spec, wanted, afspec.TaskStateDone, false)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	evidenceLog, refusal := c.closeOnEvidence(name, spec, &moves)
	if refusal != nil {
		r, _ := c.refused(dir, spec, refusal)
		r.Gate = g.Gate
		return r, refusal
	}
	r, failure := c.applyMoves(dir, name, spec, moves)
	if failure != nil {
		return r, failure
	}
	r.EvidenceLog, r.Gate = evidenceLog, g.Gate

	full, err := withSpecTrailer(top, message, filepath.Base(dir), id)
	var commit string
	committed := false
	if err == nil {
		commit, committed, err = commitAll(top, full)
	}
	if err != nil && committed {
		return c.onDisk(dir, &cli.ErrorInfo{Stage: "commit", Category: envelope.CategoryDisk, Message: fmt.Sprintf(
			"%s: task %d is done and committed, but the commit's id could not be read: %v", name, id, err)})
	}
	if err != nil {
		if werr := os.WriteFile(progressPath, before, 0o644); werr != nil {
			err = fmt.Errorf("%v; and progress.json could not be put back: %v", err, werr)
		}
		return c.onDisk(dir, &cli.ErrorInfo{Stage: "commit", Category: envelope.CategoryDisk, Message: fmt.Sprintf(
			"%s: git did not make the commit, so task %d is in progress again, as it was, and the work is left uncommitted: %v", name, id, err)})
	}
	r.Commit = commit
	r.sentence = fmt.Sprintf("%s: %s task %d done, committed in %s", tool, r.dirName(), id, short(commit))
	r.nextSet = true
	r.callNext = beginNext(r)
	return r, nil
}

// openedTask is the start commit of the task with the given id, which must be
// in progress and opened with --begin; anything else is refused at stage
// task, the state checked first.
func openedTask(name string, spec *afspec.Spec, id int) (string, *cli.ErrorInfo) {
	task, _ := spec.GetTask(id)
	started := spec.TaskStartedFrom(id)
	switch {
	case task.State != afspec.TaskStateInProgress:
		return "", &cli.ErrorInfo{Stage: "task", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"%s: task %d is %s: --finish closes a task in progress that --begin opened", name, id, task.State)}
	case started == "":
		return "", &cli.ErrorInfo{Stage: "task", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"%s: task %d is in_progress and has no started_from: it was claimed without --begin, so the commit its gate runs from "+
				"is not known; close it as it was opened, with speca %s --task %d --state done", name, id, name, id)}
	}
	return started, nil
}

// workTreeTop is the top level of the git work tree that holds root, its
// symbolic links resolved; a root outside one is refused at stage git.
func workTreeTop(root string) (string, *cli.ErrorInfo) {
	top, err := gate.Top(root)
	if err != nil {
		return "", &cli.ErrorInfo{Stage: "git", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"%s: %v; a task is closed in the git work tree it was opened in", root, err)}
	}
	if resolved, err := filepath.EvalSymlinks(top); err == nil {
		top = resolved
	}
	return top, nil
}

// readMessage reads the commit message file at path, which must exist, hold
// more than white space, be at most maxMessage bytes and lie outside the work
// tree at top; anything else is refused at stage message, naming the file.
func readMessage(path, top string) (string, *cli.ErrorInfo) {
	refuse := func(fault string) (string, *cli.ErrorInfo) {
		return "", &cli.ErrorInfo{Stage: "message", Category: envelope.CategoryInput,
			Message: fmt.Sprintf("the message file %s %s", path, fault)}
	}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return refuse("does not exist")
	case err != nil:
		return refuse(fmt.Sprintf("could not be read: %v", err))
	case strings.TrimSpace(string(b)) == "":
		return refuse("is empty: the commit needs a message")
	case len(b) > maxMessage:
		return refuse(fmt.Sprintf("is %d bytes, more than the %d a message may be", len(b), maxMessage))
	}
	abs, err := filepath.Abs(path)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if rel, rerr := filepath.Rel(top, abs); err == nil && rerr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return refuse(fmt.Sprintf("is inside the work tree %s, where the commit would take it in with the task; write it outside", top))
	}
	return string(b), nil
}

// changedSince refuses a close at stage nothing_changed when no file outside
// the package changed since the start commit, committed or not, and at stage
// spec_changed when a file of the package other than progress.json and those
// under red/ did, naming each.
func changedSince(top, dir, started string) *cli.ErrorInfo {
	paths, err := pathsSince(top, started)
	if err != nil {
		return &cli.ErrorInfo{Stage: "git", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"the changes since the task's start commit %s could not be read: %v", short(started), err)}
	}
	pkg := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		pkg = resolved
	}
	rel, _ := filepath.Rel(top, pkg)
	prefix := filepath.ToSlash(rel) + "/"
	var outside, spec []string
	for _, p := range paths {
		switch {
		case !strings.HasPrefix(p, prefix):
			outside = append(outside, p)
		case p != prefix+afspec.ProgressFileName && !strings.HasPrefix(p, prefix+"red/"):
			spec = append(spec, p)
		}
	}
	if len(outside) == 0 {
		return &cli.ErrorInfo{Stage: "nothing_changed", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"no file outside %s changed since the task's start commit %s, committed or not: a task closes on a change", rel, short(started))}
	}
	if len(spec) > 0 {
		return &cli.ErrorInfo{Stage: "spec_changed", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"the package changed since the task's start commit %s in more than progress.json and red/: %s; "+
				"the spec is not changed by a task, so restore them before the close", short(started), strings.Join(spec, ", "))}
	}
	return nil
}

// pathsSince lists, from the top level of the work tree, every path that
// differs between the commit started and the working tree, and every
// untracked path git does not ignore, each once, sorted.
func pathsSince(top, started string) ([]string, error) {
	diff, err := gitIn(top, "diff", "--name-only", "--no-renames", "-z", started)
	if err != nil {
		return nil, err
	}
	untracked, err := gitIn(top, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(diff+untracked, "\x00") {
		if p != "" && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// taskGate runs the task gate from the start commit. A verdict other than
// pass is refused at stage gate, with the gate's answer in the result.
func (c *call) taskGate(dir, started string) (*Result, *cli.ErrorInfo) {
	c.opts.gate = givenFlag{value: envelope.GateLevelTask, given: true}
	c.opts.base = givenFlag{value: started, given: true}
	r, failure := executeGate(c, dir)
	if failure != nil {
		return r, failure
	}
	if g := r.Gate; g.Verdict != envelope.GateVerdictPass {
		why := g.Reason
		if why == "" {
			why = "a command failed"
		}
		return r, &cli.ErrorInfo{Stage: "gate", Category: envelope.CategoryEvidence, Message: fmt.Sprintf(
			"the task gate from the start commit %s answered %s (%s), so the task was not closed; result.gate holds its answer",
			short(started), g.Verdict, why)}
	}
	return r, nil
}

// wouldCommit is the answer of a dry run whose checks passed: the package as
// it is, the gate, and the paths the commit would hold, every path that
// differs from HEAD or is untracked, from the top level of the work tree,
// with progress.json, which the close writes.
func (c *call) wouldCommit(dir string, spec *afspec.Spec, top string, g *Result) (*Result, *cli.ErrorInfo) {
	paths, err := pathsSince(top, "HEAD")
	if err != nil {
		return c.refused(dir, spec, &cli.ErrorInfo{Stage: "git", Category: envelope.CategoryInput,
			Message: fmt.Sprintf("the changes the commit would hold could not be read: %v", err)})
	}
	pkg := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		pkg = resolved
	}
	if rel, err := filepath.Rel(top, filepath.Join(pkg, afspec.ProgressFileName)); err == nil && !slices.Contains(paths, filepath.ToSlash(rel)) {
		paths = append(paths, filepath.ToSlash(rel))
		slices.Sort(paths)
	}
	r := c.reportOf(dir, spec)
	r.DryRun, r.Gate, r.WouldCommit = true, g.Gate, paths
	r.sentence = fmt.Sprintf("%s: %s task %s would close in a commit of %d paths (dry run, nothing written)", tool, r.dirName(), c.opts.tasks.String(), len(paths))
	flags := []string{"--task", c.opts.tasks.String(), "--finish", "--message", c.opts.message.value}
	if c.opts.timeout.given {
		flags = append(flags, "--timeout", c.opts.timeout.value.String())
	}
	r.nextSet = true
	r.callNext = []cli.Next{{Tool: tool, Input: r.SpecDir, Flags: flags, Why: "the same call without --dry-run, which closes the task and commits"}}
	return r, nil
}

// withSpecTrailer is the message with the trailer Spec: <dirName>, task <id>
// added to its trailer block, as git interpret-trailers adds one: git's own
// parser decides where the block is, so the trailer lands where git reads
// the message's trailers.
func withSpecTrailer(top, message, dirName string, id int) (string, error) {
	cmd := exec.Command("git", "interpret-trailers", "--where", "end", "--if-exists", "add",
		"--trailer", fmt.Sprintf("Spec: %s, task %d", dirName, id))
	cmd.Dir = top
	cmd.Stdin = strings.NewReader(message)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git interpret-trailers: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

// commitAll commits every change of the work tree at top with the message,
// and returns the new commit and whether one was made. When git refuses, the
// index is put back as it was and git's output is the error; an index git
// cannot write as a tree (unmerged entries) is refused before anything is
// staged.
func commitAll(top, message string) (string, bool, error) {
	file, err := os.CreateTemp("", "speca-message-")
	if err != nil {
		return "", false, err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err := file.WriteString(message); err != nil {
		_ = file.Close()
		return "", false, err
	}
	if err := file.Close(); err != nil {
		return "", false, err
	}
	index, err := gitIn(top, "write-tree")
	if err != nil {
		return "", false, err
	}
	_, err = gitIn(top, "add", "-A")
	if err == nil {
		_, err = gitIn(top, "commit", "-q", "-F", file.Name())
	}
	if err != nil {
		_, _ = gitIn(top, "read-tree", index)
		return "", false, err
	}
	commit, err := gitIn(top, "rev-parse", "HEAD")
	return commit, true, err
}

// repositoryOf is the top level of the git work tree that holds root, which
// must also hold the package at dir: the start commit and the close's commit
// are that repository's. Anything else is refused at stage git.
func repositoryOf(root, dir string) (string, *cli.ErrorInfo) {
	top, refusal := workTreeTop(root)
	if refusal != nil {
		return "", refusal
	}
	pkg := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		pkg = resolved
	}
	if rel, err := filepath.Rel(top, pkg); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", &cli.ErrorInfo{Stage: "git", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"the package %s is not in the git work tree %s of the root: a task is opened and closed in the repository that holds its package", dir, top)}
	}
	return top, nil
}

// gitIn runs git in dir and returns its output, trimmed of the white space
// that ends it; a failure carries what git printed.
func gitIn(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()+"\n"+out.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// beginNext is what follows a close: opening the next ready task with
// --begin, or nothing when no task is ready.
func beginNext(r *Result) []cli.Next {
	t := r.NextTask
	if t == nil || t.State != string(afspec.TaskStatePending) || !t.Ready {
		return nil
	}
	return []cli.Next{{Tool: tool, Input: r.SpecDir, Flags: []string{"--task", fmt.Sprint(t.ID), "--begin"},
		Why: fmt.Sprintf("task %d (%s) is the next ready task; open it", t.ID, t.Title)}}
}
