package afspec

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

// claimed is the package in dir, loaded, with task 1 claimed in memory.
func claimed(t *testing.T, dir string) *Spec {
	t.Helper()
	spec := loadFixture(t, dir)
	progress, err := spec.TransitionTask(1, string(TaskStateInProgress))
	if err != nil {
		t.Fatalf("TransitionTask = %v", err)
	}
	spec.Progress = progress
	return spec
}

// Two writers that read the same progress and claim the same task at the same
// moment: exactly one of them writes, and the other is told the file changed.
func TestSaveProgress_LetsOneOfTwoSimultaneousClaimsThrough(t *testing.T) {
	for round := 0; round < 25; round++ {
		dir := copyFixture(t, fixtureValidSpec)
		writers := []*Spec{claimed(t, dir), claimed(t, dir)}
		errs := make([]error, len(writers))
		var start, done sync.WaitGroup
		start.Add(1)
		for i, w := range writers {
			done.Add(1)
			go func() {
				defer done.Done()
				start.Wait()
				errs[i] = w.SaveProgress(dir)
			}()
		}
		start.Done()
		done.Wait()

		var wrote, refused int
		for _, err := range errs {
			var conflict *ConflictError
			switch {
			case err == nil:
				wrote++
			case errors.As(err, &conflict):
				refused++
			default:
				t.Fatalf("round %d: SaveProgress = %v", round, err)
			}
		}
		if wrote != 1 || refused != 1 {
			t.Fatalf("round %d: %d writers wrote and %d were refused; want one of each", round, wrote, refused)
		}
	}
}

// A writer that held the package while another moved a task, as a close does
// for as long as its tests run, does not write its older states over that
// move: it is refused, by a save of the progress and by a full save, and the
// file stays as the other writer left it.
func TestSave_RefusesAWriterWhoseProgressIsNoLongerTheOneOnDisk(t *testing.T) {
	dir := copyFixture(t, fixtureValidSpec)
	slow := loadFixture(t, dir)
	if err := claimed(t, dir).SaveProgress(dir); err != nil {
		t.Fatalf("the first writer: SaveProgress = %v", err)
	}
	before := treeOf(t, dir)

	var conflict *ConflictError
	if err := slow.SaveProgress(dir); !errors.As(err, &conflict) {
		t.Errorf("SaveProgress = %v; want a *ConflictError", err)
	}
	if err := slow.Save(dir); !errors.As(err, &conflict) {
		t.Errorf("Save = %v; want a *ConflictError", err)
	}
	if changed := changedFiles(before, treeOf(t, dir)); len(changed) > 0 {
		t.Errorf("a refused save changed %v", changed)
	}
	if got := loadFixture(t, dir).Plan()[0].State; got != TaskStateInProgress {
		t.Errorf("task 1 is %s; want it as the first writer left it, in_progress", got)
	}
}

// One writer saves as often as it likes, and so does a package that had no
// progress file when it was read, or that is written somewhere else.
func TestSaveProgress_TakesTheSameWritersNextSave(t *testing.T) {
	dir := copyFixture(t, fixtureValidSpec)
	spec := claimed(t, dir)
	for i := 0; i < 2; i++ {
		if err := spec.SaveProgress(dir); err != nil {
			t.Fatalf("save %d: %v", i+1, err)
		}
	}
	if err := spec.Save(dir); err != nil {
		t.Fatalf("a full save after them: %v", err)
	}
	elsewhere := copyFixture(t, fixtureValidSpec)
	if err := claimed(t, elsewhere).SaveProgress(dir); err != nil {
		t.Errorf("a package read from %s and written to another directory: %v", filepath.Base(elsewhere), err)
	}
}
