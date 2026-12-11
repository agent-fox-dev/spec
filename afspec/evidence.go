package afspec

import "slices"

// Owned lists what the task with the given id answers for with evidence, in
// the order of requirements.json: for a task of the plan, every criterion its
// criteria name, a requirement id standing for all of that requirement's
// criteria; for the integration task, every execution path. It is nil for an
// id the plan does not have.
func (s *Spec) Owned(id int) []string {
	task, ok := s.GetTask(id)
	if !ok || s.Requirements == nil {
		return nil
	}
	var out []string
	if task.Kind == TaskKindIntegration {
		for _, p := range s.Requirements.ExecutionPaths {
			out = append(out, p.Id)
		}
		return out
	}
	for _, r := range s.Requirements.Requirements {
		for _, c := range r.Criteria {
			if slices.Contains(task.Criteria, r.Id) || slices.Contains(task.Criteria, c.Id) {
				out = append(out, c.Id)
			}
		}
	}
	return out
}

// WithTaskEvidence is the progress of the package with the evidence of the
// task with the given id replaced by entries (none when entries is empty),
// and every other task as it is: a new artifact, so the receiver's progress
// is not touched. An id the plan does not have changes nothing.
func (s *Spec) WithTaskEvidence(id int, entries []EvidenceEntry) *ProgressV3Json {
	p := s.progressArtifact()
	for i := range p.Tasks {
		if p.Tasks[i].Id == id {
			p.Tasks[i].Evidence = cloneEvidence(entries)
		}
	}
	return p
}

// TaskEvidence is a copy of the evidence progress.json holds for the task
// with the given id, sharing nothing with the package: for each criterion the
// task owns (for the integration task, each execution path), the tests that
// cover it and the runs speca recorded of them. It is nil for a task with
// none.
func (s *Spec) TaskEvidence(id int) []EvidenceEntry {
	if s == nil || s.Progress == nil || s.staleEntry(id) {
		return nil
	}
	for _, e := range s.Progress.Tasks {
		if e.Id == id {
			return cloneEvidence(e.Evidence)
		}
	}
	return nil
}

// TaskTouched is a copy of the files progress.json records for the task with
// the given id: what its touches named when its evidence was recorded, each
// with its hash or as absent. It is nil for a task with none.
func (s *Spec) TaskTouched(id int) []TouchedFile {
	e := s.progressEntry(id)
	if e == nil || len(e.Touched) == 0 {
		return nil
	}
	out := make([]TouchedFile, len(e.Touched))
	for i, f := range e.Touched {
		out[i] = TouchedFile{Path: f.Path, Sha256: cloneOf(f.Sha256), Absent: cloneOf(f.Absent)}
	}
	return out
}

// TaskForced is when the task with the given id was closed without the
// checks of its evidence, as progress.json records it, and nil for a task
// that was not.
func (s *Spec) TaskForced(id int) *string {
	if e := s.progressEntry(id); e != nil {
		return cloneOf(e.Forced)
	}
	return nil
}

// progressEntry is the entry progress.json holds for the task with the given
// id, nil when it holds none.
func (s *Spec) progressEntry(id int) *TaskProgress {
	if s == nil || s.Progress == nil || s.staleEntry(id) {
		return nil
	}
	for i := range s.Progress.Tasks {
		if s.Progress.Tasks[i].Id == id {
			return &s.Progress.Tasks[i]
		}
	}
	return nil
}

// cloneOf is a pointer to a copy of what p points to, nil for nil.
func cloneOf[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// cloneEvidence is a copy of entries that shares nothing with them, nil for
// none.
func cloneEvidence(entries []EvidenceEntry) []EvidenceEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]EvidenceEntry, len(entries))
	for i, e := range entries {
		out[i] = EvidenceEntry{Covers: e.Covers, Tests: make([]EvidenceTest, len(e.Tests)),
			NoRed: cloneOf(e.NoRed), ChangedAfterRed: cloneOf(e.ChangedAfterRed)}
		for _, f := range e.Files {
			out[i].Files = append(out[i].Files, EvidenceFile{Path: f.Path, Red: f.Red, Green: cloneOf(f.Green)})
		}
		for j, t := range e.Tests {
			out[i].Tests[j] = EvidenceTest{Test: t.Test, Failed: cloneRun(t.Failed), Passed: cloneRun(t.Passed)}
		}
	}
	return out
}

func cloneRun(r *EvidenceRun) *EvidenceRun {
	if r == nil {
		return nil
	}
	c := EvidenceRun{At: r.At}
	if r.Tree != nil {
		tree := *r.Tree
		c.Tree = &tree
	}
	return &c
}
