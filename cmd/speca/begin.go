package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
	"github.com/agent-fox-dev/spec/internal/scopedrender"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// executeBegin is the begin form: speca <spec> --task N --begin
// [--markdown-file <file>].
//
// It opens one task: it claims the task as --state in_progress does and
// records the commit HEAD names as its started_from in the same write, or
// answers a task already opened that way as it stands. The package is
// checked as the task form checks it, then the git work tree, then the task,
// and the render asked for is written before the claim, so that a refusal at
// any of them leaves the package as it was and no render behind.
func executeBegin(c *call, dir string) (*Result, *cli.ErrorInfo) {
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
	// c.opts.tasks was checked with the flags: it names one task id.
	wanted, _ := parseTaskSpec(c.opts.tasks)
	if refusal := checkNamedTasks(name, spec, wanted); refusal != nil {
		return nil, refusal
	}
	id := wanted.ids[0]

	if _, refusal := repositoryOf(c.root, dir); refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	head, refusal := headCommit(c.root)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	task, _ := spec.GetTask(id)
	started := spec.TaskStartedFrom(id)
	var moves movePlan
	switch {
	case task.State == afspec.TaskStateInProgress && started == "":
		return c.refused(dir, spec, &cli.ErrorInfo{Stage: "task", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"%s: task %d is in_progress and has no started_from: it was claimed without --begin, so the commit it started from "+
				"is not known, and a guessed one would scope its gate wrongly; close it as it was opened, with "+
				"speca %s --task %d --state done", name, id, name, id)})
	case task.State != afspec.TaskStateInProgress:
		if moves, refusal = planMoves(name, spec, wanted, afspec.TaskStateInProgress, false); refusal != nil {
			return c.refused(dir, spec, refusal)
		}
		setStartedFrom(moves.after, id, head)
		started = head
	}

	existed := false
	if c.opts.markdownFile.given {
		_, err := os.Lstat(c.opts.markdownFile.value)
		existed = err == nil
	}
	path, refusal := c.writeTaskRender(spec, id)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	r, failure := c.applyMoves(dir, name, spec, moves)
	if failure != nil {
		// A render the claim did not follow is taken back, unless a file was
		// there before it.
		if path != "" && !existed {
			_ = os.Remove(path)
		}
		return r, failure
	}
	for _, t := range r.Tasks {
		if t.ID == id {
			info := t
			r.Task = &info
		}
	}
	r.Resumed = len(moves.moves) == 0
	r.MarkdownFile = path
	r.sentence = fmt.Sprintf("%s: %s task %d opened from %s", tool, r.dirName(), id, short(started))
	if r.Resumed {
		r.sentence = fmt.Sprintf("%s: %s task %d is in progress from %s, as it was", tool, r.dirName(), id, short(started))
	}
	// The task is open: what comes next is its work, not a call.
	r.nextSet = true
	return r, nil
}

// headCommit is the commit HEAD names in the git work tree that holds root.
// A root outside a work tree, or in one with no commit yet, is refused at
// stage git, naming root.
func headCommit(root string) (string, *cli.ErrorInfo) {
	top, err := gate.Top(root)
	if err != nil {
		return "", &cli.ErrorInfo{Stage: "git", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"%s: %v; a task is opened in a git work tree, from the commit HEAD names", root, err)}
	}
	id, err := gate.Commit(top, "HEAD")
	if err != nil {
		return "", &cli.ErrorInfo{Stage: "git", Category: envelope.CategoryInput, Message: fmt.Sprintf(
			"the git work tree of %s has no commit yet; a task is opened from the commit HEAD names, so commit first", root)}
	}
	return id, nil
}

// writeTaskRender writes the task's scoped render, the bytes specr <package>
// --task N writes, to the file --markdown-file names, and returns the file's
// absolute path; "" without --markdown-file. A render that cannot be written
// is refused at stage disk.
func (c *call) writeTaskRender(spec *afspec.Spec, id int) (string, *cli.ErrorInfo) {
	if !c.opts.markdownFile.given {
		return "", nil
	}
	path, err := filepath.Abs(c.opts.markdownFile.value)
	if err == nil {
		err = cli.WriteAtomic(path, []byte(scopedrender.Task(spec, id, c.specsDir, nil).Markdown))
	}
	if err != nil {
		return "", &cli.ErrorInfo{Stage: "disk", Category: envelope.CategoryDisk, Message: fmt.Sprintf(
			"the render of task %d could not be written to %s: %v; the task was not opened", id, c.opts.markdownFile.value, err)}
	}
	return path, nil
}

// setStartedFrom records in p the commit the task with the given id starts
// from.
func setStartedFrom(p *afspec.ProgressV3Json, id int, commit string) {
	for i := range p.Tasks {
		if p.Tasks[i].Id == id {
			p.Tasks[i].StartedFrom = &commit
		}
	}
}
