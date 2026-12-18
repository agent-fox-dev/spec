package main

import (
	"maps"
	"slices"
	"strconv"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/gate"
)

// The states of a test's record of a run in its environment.
const (
	// recordCurrent is a pass recorded on a commit from which no file the
	// task touches has changed.
	recordCurrent = "current"
	// recordStale is a pass recorded on a commit from which a file the task
	// touches has changed, or on one the repository does not hold.
	recordStale = "stale"
	// recordMissing is no record of a pass in the environment.
	recordMissing = "missing"
)

// records judges the records of runs in an environment against the working
// tree, which it reads once, when the first pass needs it, and every package
// of a call shares (ADR 42).
type records struct {
	snaps map[string]*gate.Snapshot
	seen  map[string]string
}

func newRecords() *records {
	return &records{snaps: map[string]*gate.Snapshot{}, seen: map[string]string{}}
}

// close removes the snapshots the records read.
func (r *records) close() {
	for _, s := range r.snaps {
		if s != nil {
			s.Close()
		}
	}
}

// state is the state of the record of a test of the task with the given id
// whose check runs in env: missing unless it is a pass in env; stale when a
// file under a path the task touches (any file, for a task that names none)
// differs between the record's commit and the working tree, the package's
// own progress.json and red/ left out, or when the repository does not hold
// the commit or the tree cannot be read; current otherwise.
func (r *records) state(spec *afspec.Spec, taskID int, run *afspec.EnvironmentRun, env string) string {
	if run == nil || run.Environment != env || run.Status != afspec.EnvironmentRunStatusPass {
		return recordMissing
	}
	key := spec.Dir + "\x00" + run.Commit + "\x00" + strconv.Itoa(taskID)
	if state, ok := r.seen[key]; ok {
		return state
	}
	state := recordStale
	if snap := r.snapshot(spec.Dir); snap != nil && snap.HasCommit(run.Commit) {
		var touches []string
		if task, ok := spec.GetTask(taskID); ok {
			touches = task.Touches
		}
		if patch, err := snap.Diff(run.Commit, touches, ownFiles(spec.Dir)); err == nil && len(patch) == 0 {
			state = recordCurrent
		}
	}
	r.seen[key] = state
	return state
}

// snapshot is the snapshot of the work tree that holds dir, nil when it
// cannot be read.
func (r *records) snapshot(dir string) *gate.Snapshot {
	top, err := gate.Top(dir)
	if err != nil {
		return nil
	}
	if s, ok := r.snaps[top]; ok {
		return s
	}
	s, err := gate.Snap(top)
	if err != nil {
		s = nil
	}
	r.snaps[top] = s
	return s
}

// environmentTally counts the records of the tests of each environment.
type environmentTally map[string]*envelope.EnvironmentRecords

func (t environmentTally) add(env, state string) {
	e, ok := t[env]
	if !ok {
		e = &envelope.EnvironmentRecords{Name: env}
		t[env] = e
	}
	switch state {
	case recordCurrent:
		e.Current++
	case recordStale:
		e.Stale++
	default:
		e.Missing++
	}
}

// list is the counts in name order, nil when no test was counted.
func (t environmentTally) list() []envelope.EnvironmentRecords {
	var out []envelope.EnvironmentRecords
	for _, name := range slices.Sorted(maps.Keys(t)) {
		out = append(out, *t[name])
	}
	return out
}
