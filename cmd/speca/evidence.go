package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/evidence"
	"github.com/agent-fox-dev/spec/internal/gate"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// The limits of an evidence file.
const (
	maxEvidenceFileBytes = 1 << 20
	maxTestsPerEntry     = 50
	maxTestsPerFile      = 500
	maxIdentifierChars   = 500
	maxNoRedChars        = 500
	maxFilesPerEntry     = 20
	maxFilePathChars     = 500
	maxChangedChars      = 500
	maxTouchedFiles      = 200
)

// fileEntry is one entry of an evidence file as it is read: a criterion (for
// the integration task, a path), its tests and, for an exemption, the reason.
type fileEntry struct {
	Covers *string  `json:"covers"`
	Tests  []string `json:"tests"`
	NoRed  *string  `json:"no_red"`
	// Files are the files that hold the entry's tests, from the repository's
	// top level, and ChangedAfterRed the declaration that one of them changed
	// after its failing run, with the reason (ADR 35).
	Files           *[]string `json:"files"`
	ChangedAfterRed *string   `json:"changed_after_red"`
}

// files are the files the entry names, cleaned and with forward slashes, as
// they are recorded.
func (e fileEntry) files() []string {
	if e.Files == nil {
		return nil
	}
	out := make([]string, len(*e.Files))
	for i, f := range *e.Files {
		out[i] = cleanFile(f)
	}
	return out
}

// cleanFile is a path of an evidence file as it is recorded.
func cleanFile(f string) string { return filepath.ToSlash(filepath.Clean(filepath.FromSlash(f))) }

// readEvidenceFile reads and checks the evidence file at path before anything
// of the package is read. Anything wrong with it is a usage error, naming
// every fault found.
func readEvidenceFile(path string) ([]fileEntry, *cli.ErrorInfo) {
	usage := func(format string, args ...any) *cli.ErrorInfo {
		return cli.UsageFailure(fmt.Errorf("--evidence %s: "+format, append([]any{path}, args...)...), nil)
	}
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, usage("cannot be read: %v", err)
	case info.IsDir():
		return nil, usage("is a directory, not an evidence file")
	case info.Size() > maxEvidenceFileBytes:
		return nil, usage("is %d bytes, and an evidence file is at most %d (1 MiB)", info.Size(), maxEvidenceFileBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, usage("cannot be read: %v", err)
	}
	var file struct {
		Evidence *[]fileEntry `json:"evidence"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, usage("is not an evidence file, the JSON object {\"evidence\": [{\"covers\", \"tests\", \"no_red\", \"files\", \"changed_after_red\"}]}: %v", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, usage("holds more than the one JSON object of an evidence file")
	}
	if file.Evidence == nil {
		return nil, usage("has no evidence list: an evidence file is {\"evidence\": [{\"covers\", \"tests\", \"no_red\", \"files\", \"changed_after_red\"}]}")
	}
	var faults []string
	distinct := map[string]bool{}
	for i, e := range *file.Evidence {
		at := fmt.Sprintf("entry %d", i+1)
		if e.Covers == nil || *e.Covers == "" {
			faults = append(faults, at+" has no covers: the id of the criterion (or path) its tests cover")
		}
		if n := len(e.Tests); n < 1 || n > maxTestsPerEntry {
			faults = append(faults, fmt.Sprintf("%s has %d tests, and an entry has 1 to %d", at, n, maxTestsPerEntry))
		}
		faults = append(faults, fileFaults(at, e)...)
		for _, test := range e.Tests {
			switch {
			case test == "" || len([]rune(test)) > maxIdentifierChars:
				faults = append(faults, fmt.Sprintf("%s has a test identifier of %d characters, and one has 1 to %d", at, len([]rune(test)), maxIdentifierChars))
			case strings.HasPrefix(test, "-"):
				// The runners hand the identifier to go test (and to the custom
				// runner) as an argument, so a leading dash turns it into a flag
				// (-run=..., -count=...) that the tool reads and we never meant.
				faults = append(faults, fmt.Sprintf("%s has a test identifier that begins with a dash, %q: go test would read it as a flag", at, test))
			case strings.ContainsAny(test, "\r\n"):
				faults = append(faults, fmt.Sprintf("%s has a test identifier with a line break, %q", at, test))
			}
			distinct[test] = true
		}
		if e.NoRed != nil && (*e.NoRed == "" || len([]rune(*e.NoRed)) > maxNoRedChars) {
			faults = append(faults, fmt.Sprintf("%s has a no_red of %d characters, and a reason has 1 to %d", at, len([]rune(*e.NoRed)), maxNoRedChars))
		}
	}
	if len(distinct) > maxTestsPerFile {
		faults = append(faults, fmt.Sprintf("it names %d distinct tests, and an evidence file names at most %d", len(distinct), maxTestsPerFile))
	}
	if len(faults) > 0 {
		return nil, usage("%s", strings.Join(faults, "; "))
	}
	return *file.Evidence, nil
}

// fileFaults are what is wrong with the files and the declared change of an
// entry of an evidence file, as far as the entry itself shows it.
func fileFaults(at string, e fileEntry) []string {
	var faults []string
	if e.ChangedAfterRed != nil {
		switch n := len([]rune(*e.ChangedAfterRed)); {
		case n == 0 || n > maxChangedChars:
			faults = append(faults, fmt.Sprintf("%s has a changed_after_red of %d characters, and one has 1 to %d", at, n, maxChangedChars))
		case e.Files == nil:
			faults = append(faults, at+" has a changed_after_red and no files: the declaration is about the files the entry names")
		}
	}
	if e.Files == nil {
		return faults
	}
	if n := len(*e.Files); n == 0 || n > maxFilesPerEntry {
		faults = append(faults, fmt.Sprintf("%s names %d files, and an entry that has files names 1 to %d", at, n, maxFilesPerEntry))
	}
	seen := map[string]bool{}
	for _, f := range *e.Files {
		clean := cleanFile(f)
		switch {
		case f == "" || len([]rune(f)) > maxFilePathChars:
			faults = append(faults, fmt.Sprintf("%s has a path of %d characters in files, and one has 1 to %d", at, len([]rune(f)), maxFilePathChars))
		case filepath.IsAbs(filepath.FromSlash(f)) || clean == ".." || strings.HasPrefix(clean, "../"):
			faults = append(faults, fmt.Sprintf("%s names %q in files, which is not a path from the repository's top level", at, f))
		case seen[clean]:
			faults = append(faults, fmt.Sprintf("%s names %q in files twice", at, f))
		}
		seen[clean] = true
	}
	return faults
}

// touchedFiles are the files the touches name under top, sorted by path: a
// file with its hash, a path that names nothing as absent, and a directory
// as the files in it that git lists as tracked or as untracked and not
// ignored. A symbolic link is not followed, and is no file of the task. Past
// maxTouchedFiles it hashes nothing and returns none, with the count. A
// directory git cannot list is an error: files left out would read as files
// that changed.
func touchedFiles(top string, touches []string) ([]afspec.TouchedFile, int, error) {
	absent := map[string]bool{}
	for _, touch := range touches {
		path := cleanFile(touch)
		if touch == "" || filepath.IsAbs(filepath.FromSlash(touch)) || path == ".." || strings.HasPrefix(path, "../") {
			continue
		}
		info, err := os.Lstat(filepath.Join(top, filepath.FromSlash(path)))
		switch {
		case err != nil:
			absent[path] = true
		case info.Mode().IsRegular():
			absent[path] = false
		case info.IsDir():
			listed, err := gate.ListFiles(top, path)
			if err != nil {
				return nil, 0, fmt.Errorf("the files under %s could not be listed: %w", path, err)
			}
			for _, f := range listed {
				if in, err := os.Lstat(filepath.Join(top, filepath.FromSlash(f))); err == nil && in.Mode().IsRegular() {
					absent[f] = false
				}
			}
		}
	}
	if len(absent) > maxTouchedFiles {
		return nil, len(absent), nil
	}
	var out []afspec.TouchedFile
	for _, path := range slices.Sorted(maps.Keys(absent)) {
		file := afspec.TouchedFile{Path: path}
		if sum := fileNow(top, path); !absent[path] && sum != "" {
			file.Sha256 = &sum
		} else {
			gone := true
			file.Absent = &gone
		}
		out = append(out, file)
	}
	return out, len(out), nil
}

// touchedAtEvidence are the files an implement task touches as they are at
// its evidence call, in a git work tree; none for the integration task and
// outside one. Too many to hash are none as well, with the warning that says
// so; files that cannot be listed are the error.
func (c *call) touchedAtEvidence(task *afspec.PlannedTask, ran testRun) ([]afspec.TouchedFile, *plannedWarning, error) {
	if task.Kind != afspec.TaskKindImplement || ran.tree == nil {
		return nil, nil, nil
	}
	touched, n, err := touchedFiles(c.repoTop(), task.Touches)
	if err != nil {
		return nil, nil, err
	}
	if n > maxTouchedFiles {
		return nil, &plannedWarning{cli.WarnEvidenceTouchesUnhashed, "low", fmt.Sprintf(
			"the touches of task %d name %d files, and speca hashes %d at most: none was recorded, so its close will not tell "+
				"whether anything but tests changed", task.Id, n, maxTouchedFiles)}, nil
	}
	return touched, nil, nil
}

// setTouched sets the touched files of the task with the given id in p, nil
// for none.
func setTouched(p *afspec.ProgressV3Json, id int, touched []afspec.TouchedFile) {
	for i := range p.Tasks {
		if p.Tasks[i].Id == id {
			p.Tasks[i].Touched = touched
		}
	}
}

// repoTop is the directory the files of an evidence file are named from: the
// top level of the git work tree that holds the root, or the root outside
// one.
func (c *call) repoTop() string {
	if c.top == "" {
		c.top = c.root
		if top, err := gate.Top(c.root); err == nil {
			c.top = top
		}
	}
	return c.top
}

// hashFile is the SHA-256 of the file's bytes, in lowercase hex.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashNamedFiles hashes every file the entries name, under top. A file that
// is not there, is no regular file (a symbolic link is none: it could name a
// file outside the repository) or cannot be read is a usage error that
// names its entry: the call was given a file speca cannot hold the close to.
func hashNamedFiles(path, top string, entries []fileEntry) (map[string]string, *cli.ErrorInfo) {
	hashes := map[string]string{}
	var faults []string
	for i, e := range entries {
		for _, f := range e.files() {
			if _, done := hashes[f]; done {
				continue
			}
			full := filepath.Join(top, filepath.FromSlash(f))
			info, err := os.Lstat(full)
			switch {
			case err != nil:
				faults = append(faults, fmt.Sprintf("entry %d names %q in files, which cannot be read under %s: %v", i+1, f, top, err))
				continue
			case !info.Mode().IsRegular():
				faults = append(faults, fmt.Sprintf("entry %d names %q in files, which is not a file", i+1, f))
				continue
			}
			sum, err := hashFile(full)
			if err != nil {
				faults = append(faults, fmt.Sprintf("entry %d names %q in files, which cannot be read: %v", i+1, f, err))
				continue
			}
			hashes[f] = sum
		}
	}
	if len(faults) > 0 {
		return nil, cli.UsageFailure(fmt.Errorf("--evidence %s: %s", path, strings.Join(faults, "; ")), nil)
	}
	return hashes, nil
}

// executeEvidence is the evidence form: speca <spec> --task N --evidence
// <file>. It runs every test of the file once, and records each test's
// failing run, the one that has to happen before the task's implementation
// exists (ADR 26). The file is read first, then the package; a call that is
// refused writes nothing.
func executeEvidence(c *call, dir string) (*Result, *cli.ErrorInfo) {
	entries, failure := readEvidenceFile(c.opts.evidence.value)
	if failure != nil {
		return nil, failure
	}
	hashes, failure := hashNamedFiles(c.opts.evidence.value, c.repoTop(), entries)
	if failure != nil {
		return nil, failure
	}
	spec, failure := load(dir)
	if failure != nil {
		return nil, failure
	}
	name := specpkg.Display(dir, c.root)
	if specpkg.Legacy(spec) {
		return nil, cli.UsageFailure(fmt.Errorf("%s is format version %d, and speca records evidence for format version %d only",
			name, spec.SchemaVersion, afspec.SchemaVersion), nil)
	}
	if refusal := unwritable(name, spec); refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	wanted, _ := parseTaskSpec(c.opts.tasks) // checked with the flags: one id
	if refusal := checkNamedTasks(name, spec, wanted); refusal != nil {
		return nil, refusal
	}
	id := wanted.ids[0]
	task, _ := spec.GetTask(id)
	if refusal := takesEvidence(name, spec, task); refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	if refusal := checkCovers(name, spec, task, entries); refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	if unknown := progressUnknownKeys(spec.Validate().Errors); len(unknown) > 0 {
		return c.refused(dir, spec, &cli.ErrorInfo{Stage: "validate", Category: envelope.CategoryInvalidSpec,
			Message: fmt.Sprintf("%s holds keys the schema does not allow, and a save would delete them: %s; remove them yourself", name, strings.Join(unknown, ", "))})
	}

	var tests []string
	for _, e := range entries {
		for _, t := range e.Tests {
			if !slices.Contains(tests, t) {
				tests = append(tests, t)
			}
		}
	}
	ran, failure := c.runEvidenceTests(name, spec, tests, true)
	if failure != nil {
		return c.refused(dir, spec, failure)
	}

	recorded, runs, refusal := judgeFirstRun(name, spec, task, entries, ran, hashes)
	if refusal != nil {
		return c.refused(dir, spec, refusal)
	}
	// The files the task touches are recorded as they are when its tests are
	// first seen failing: a call that keeps a failing run keeps them too, and
	// so does one that records no failing run for a task that has them, or a
	// second call of a task whose entries are all exempt would take the
	// implementation for the starting point.
	rerecord := !runs.kept && (runs.fresh || len(spec.TaskTouched(id)) == 0)
	spec.Progress = spec.WithTaskEvidence(id, recorded)
	if rerecord {
		touched, warning, err := c.touchedAtEvidence(task, ran)
		if err != nil {
			return c.refused(dir, spec, &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
				Message: fmt.Sprintf("%s: the files task %d touches could not be recorded, and nothing was written: %v", name, id, err)})
		}
		setTouched(spec.Progress, id, touched)
		if warning != nil {
			ran.warnings = append(ran.warnings, *warning)
		}
	}
	spec.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	spec.Progress.UpdatedAt = spec.UpdatedAt
	validity := validateWritten(spec, afspec.ProgressFileName)
	if r, failure := c.writeEvidence(dir, name, spec, id, &ran, runs.fresh); failure != nil || r != nil {
		return r, failure
	}
	for _, w := range ran.warnings {
		c.run.Warn(w.code, w.severity, "%s", w.message)
	}
	r := c.reportWith(dir, spec, validity)
	r.evidenceForm, r.DryRun, r.EvidenceLog = true, c.opts.dryRun, ran.log
	r.Changes = []envelope.Change{{Kind: "evidence", ID: id}}
	if c.opts.dryRun {
		r.nextSet = true
		r.callNext = []cli.Next{{Tool: tool, Input: r.SpecDir, Flags: []string{"--task", strconv.Itoa(id), "--evidence", c.opts.evidence.value},
			Why: "the same call without --dry-run, which records this evidence"}}
	}
	return r, nil
}

// writeEvidence writes the evidence the call records: the patch of a failing
// run it records first, then progress.json, and the patch is taken back when
// progress.json is not written, so that red/ holds no patch nothing records.
// It writes nothing on a dry run, and warns of a patch too large to store. A
// result or a failure it returns is the call's answer.
func (c *call) writeEvidence(dir, name string, spec *afspec.Spec, id int, ran *testRun, fresh bool) (*Result, *cli.ErrorInfo) {
	if fresh && len(ran.patch) > maxRedPatch {
		ran.warnings = append(ran.warnings, plannedWarning{cli.WarnEvidenceRedNotStored, "low", fmt.Sprintf(
			"task %d: the patch of the failing run's working tree against its commit is %d bytes, more than the %d a patch is stored at: "+
				"the run records its commit and patch_not_stored, and no patch", id, len(ran.patch), maxRedPatch)})
	}
	if c.opts.dryRun {
		return nil, nil
	}
	var stored string
	if fresh {
		var err error
		if stored, err = storeRedPatch(spec, ran.patch); err != nil {
			return c.refused(dir, spec, &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
				Message: fmt.Sprintf("%s: the patch of the failing run could not be written, and nothing was recorded: %v", name, err)})
		}
	}
	if failure := writeProgress(spec, name); failure != nil {
		if stored != "" {
			_ = os.Remove(stored)
		}
		return c.onDisk(dir, failure)
	}
	return nil, nil
}

// failingRun is the record of a test seen failing in the run: when and on
// which tree, and, in a work tree with a commit, the commit and the patch
// that turns it into that tree, by its SHA-256, or patch_not_stored when it
// is too large to keep.
func (ran testRun) failingRun() *afspec.EvidenceRun {
	run := &afspec.EvidenceRun{At: ran.at, Tree: ran.tree, Commit: ran.commit}
	switch {
	case len(ran.patch) == 0:
	case len(ran.patch) > maxRedPatch:
		stored := true
		run.PatchNotStored = &stored
	default:
		sum := sha256.Sum256(ran.patch)
		hash := hex.EncodeToString(sum[:])
		run.Patch = &hash
	}
	return run
}

// storeRedPatch writes the patch of a failing run to the package's red/,
// named by its SHA-256, unless it is empty, too large, or there already, and
// returns the path of the file it wrote, "" when it wrote none. The file is
// written whole or not at all, since one that is there is never written
// again.
func storeRedPatch(spec *afspec.Spec, patch []byte) (string, error) {
	if len(patch) == 0 || len(patch) > maxRedPatch {
		return "", nil
	}
	sum := sha256.Sum256(patch)
	path := filepath.Join(spec.Dir, redDir, hex.EncodeToString(sum[:])+".patch")
	if _, err := os.Stat(path); err == nil {
		return "", nil
	}
	if err := cli.WriteAtomic(path, patch); err != nil {
		return "", err
	}
	return path, nil
}

// takesEvidence refuses a package that does not require evidence, and a task
// that is not in progress, saying why.
func takesEvidence(name string, spec *afspec.Spec, task *afspec.PlannedTask) *cli.ErrorInfo {
	refuse := func(format string, args ...any) *cli.ErrorInfo {
		return &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence, Message: fmt.Sprintf(format, args...)}
	}
	switch {
	case spec.Status == string(afspec.PrdFrontmatterV3JsonStatusDraft):
		return refuse("%s is a draft: evidence is recorded for the tasks of an active package activated with a contract_hash, so activate it first", name)
	case !spec.RequiresEvidence():
		return refuse("%s has no contract_hash: it was activated before evidence was recorded, and its tasks close as they did without it", name)
	case task.State != afspec.TaskStateInProgress:
		return refuse("%s: task %d is %s, and evidence is recorded for a task in progress, once its tests are written and before it is implemented "+
			"(claim it with --task %d --state in_progress)", name, task.Id, task.State, task.Id)
	}
	return nil
}

// checkCovers refuses an evidence file one of whose covers the task does not
// own, or names in two entries, naming every such covers.
func checkCovers(name string, spec *afspec.Spec, task *afspec.PlannedTask, entries []fileEntry) *cli.ErrorInfo {
	owned := spec.Owned(task.Id)
	var faults []string
	seen := map[string]int{}
	for _, e := range entries {
		seen[*e.Covers]++
		switch {
		case seen[*e.Covers] == 2:
			faults = append(faults, fmt.Sprintf("%s is given in more than one entry", *e.Covers))
		case seen[*e.Covers] == 1 && !slices.Contains(owned, *e.Covers):
			faults = append(faults, fmt.Sprintf("task %d does not own %s", task.Id, *e.Covers))
		}
	}
	if len(faults) == 0 {
		return nil
	}
	return &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
		Message: fmt.Sprintf("%s: the evidence of task %d is refused, and nothing was written: %s (it owns %s)",
			name, task.Id, strings.Join(faults, "; "), strings.Join(owned, ", "))}
}

// testRun is what one run of a package's tests found, and what it would say
// if the call goes ahead.
type testRun struct {
	status   map[string]evidence.Status
	at       string
	tree     *string
	log      string
	warnings []plannedWarning
	// commit is the commit HEAD named when the run began, nil outside a
	// work tree or before the first commit; patch turns it into tree, empty
	// when they are the same.
	commit *string
	patch  []byte
}

// maxRedPatch is the largest patch of a failing run that is stored: a
// larger one is a change no reviewer reads back, and would bloat the
// repository.
const maxRedPatch = 1 << 20

// redDir is the directory of a package that holds the patches of its
// failing runs.
const redDir = "red"

// runEvidenceTests runs the tests once through the package's evidence command,
// or the built-in Go runner, in --dir, under --timeout, with its log in the
// gate's state directory. It reads the tree id first, since the tests may
// change the tree, and leaves the package's progress.json out of it: speca
// writes that file between the failing run and the passing one (ADR 35). A run that could not reach its end is the failure.
// With withPatch, the run also holds the patch of the tree against its
// commit, which only a failing run records.
func (c *call) runEvidenceTests(name string, spec *afspec.Spec, tests []string, withPatch bool) (testRun, *cli.ErrorInfo) {
	repo, at := c.root, time.Now().UTC().Format(time.RFC3339)
	var tree, commit *string
	var patch []byte
	if snap, err := gate.Snap(c.root, ownFiles(spec.Dir)...); err == nil {
		repo, tree = snap.Top, &snap.ID
		if snap.Commit != "" {
			commit = &snap.Commit
		}
		if snap.Commit != "" && withPatch {
			if patch, err = snap.Diff(snap.Commit, nil, nil); err != nil {
				snap.Close()
				return testRun{}, &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
					Message: fmt.Sprintf("%s: the changes of the working tree could not be read, and nothing was written: %v", name, err)}
			}
		}
		snap.Close()
	}
	run, err := c.runTests(evidenceCommand(spec), repo, tests)
	if err != nil {
		return testRun{}, &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
			Message: fmt.Sprintf("%s: the tests could not be run, and nothing was written: %v", name, err)}
	}
	run.at, run.tree, run.commit, run.patch = at, tree, commit, patch
	return run, nil
}

// evidenceCommand is the package's evidence command, "" for the built-in Go
// runner.
func evidenceCommand(spec *afspec.Spec) string {
	if spec.Tasks != nil && spec.Tasks.TestCommands.EvidenceTests != nil {
		return *spec.Tasks.TestCommands.EvidenceTests
	}
	return ""
}

// runTests runs the tests once through command, or the built-in Go runner
// when it is "", in --dir, under --timeout, with its log in the state
// directory of the repository at repo. A run that could not reach its end
// is the error.
func (c *call) runTests(command, repo string, tests []string) (testRun, error) {
	run := testRun{at: time.Now().UTC().Format(time.RFC3339)}
	runner := evidence.Runner{Dir: c.root, Timeout: c.opts.timeout.value, Command: command}
	if store, err := gate.OpenStore(repo); err == nil {
		runner.LogDir = store.LogDir()
	} else {
		run.warnings = append(run.warnings, plannedWarning{cli.WarnEvidenceLogNotWritten, "low", fmt.Sprintf(
			"the state directory could not be written (%v): the tests ran, and no log of them was kept", err)})
	}
	res, err := runner.Run(tests)
	if err != nil {
		return testRun{}, err
	}
	run.status, run.log = res.Status, res.Log
	if res.NoLog != "" {
		run.warnings = append(run.warnings, plannedWarning{cli.WarnEvidenceLogNotWritten, "low", fmt.Sprintf(
			"the log could not be written under %s (%s): the tests ran, and no log of them was kept", runner.LogDir, res.NoLog)})
	}
	return run, nil
}

// failingRuns says what a call of the evidence form did with the failing
// runs: kept one recorded before, and recorded one anew.
type failingRuns struct{ kept, fresh bool }

// filesBefore are the files the task's evidence names so far: for each
// entry, by what it covers, the hash recorded for each path, and for each
// path every hash an entry holds for it.
type filesBefore struct {
	of   map[string]map[string]string
	reds map[string][]string
}

func recordedFiles(entries []afspec.EvidenceEntry) filesBefore {
	b := filesBefore{of: map[string]map[string]string{}, reds: map[string][]string{}}
	for _, e := range entries {
		files := map[string]string{}
		for _, f := range e.Files {
			files[f.Path] = f.Red
			b.reds[f.Path] = append(b.reds[f.Path], f.Red)
		}
		b.of[e.Covers] = files
	}
	return b
}

// binds reports whether the failing runs recorded before still stand for the
// entry: it names the files it named then, each as it was or, with a
// declared change, whatever it is now. An entry for something not covered
// before may name only files another entry holds as they are. A file named
// for the first time, or no longer named, binds nothing: the hash recorded
// with a failing run is the hash the test failed on.
func (b filesBefore) binds(e fileEntry, hashes map[string]string) bool {
	named := e.files()
	before, known := b.of[*e.Covers]
	if !known {
		for _, f := range named {
			if !slices.Contains(b.reds[f], hashes[f]) {
				return false
			}
		}
		return true
	}
	if len(named) != len(before) {
		return false
	}
	for _, f := range named {
		if red, ok := before[f]; !ok || red != hashes[f] && e.ChangedAfterRed == nil {
			return false
		}
	}
	return true
}

// judgeFirstRun applies the rules of the evidence form to what the run found,
// and returns the task's evidence as the file and the run make it. A test
// that already has a failing run keeps it, whatever its status now, while
// every entry that lists it still binds it to its files. A test
// every entry of which is exempt, and every test of the integration task,
// must pass or fail and gets no failing run. Every other test must fail, and
// the run is recorded as its failing run. Every test that breaks its rule is
// named in the refusal.
func judgeFirstRun(name string, spec *afspec.Spec, task *afspec.PlannedTask, entries []fileEntry, ran testRun, hashes map[string]string) (recorded []afspec.EvidenceEntry, runs failingRuns, refusal *cli.ErrorInfo) {
	failedBefore := map[string]*afspec.EvidenceRun{}
	for _, e := range spec.TaskEvidence(task.Id) {
		for _, t := range e.Tests {
			if t.Failed != nil {
				failedBefore[t.Test] = t.Failed
			}
		}
	}
	before := recordedFiles(spec.TaskEvidence(task.Id))
	bound := make([]bool, len(entries))
	for i, e := range entries {
		if bound[i] = before.binds(e, hashes); !bound[i] {
			for _, t := range e.Tests {
				delete(failedBefore, t)
			}
		}
	}
	exempt := map[string]bool{}
	for _, e := range entries {
		for _, t := range e.Tests {
			listed, ok := exempt[t]
			exempt[t] = (listed || !ok) && e.NoRed != nil
		}
	}
	integration := task.Kind == afspec.TaskKindIntegration

	var faults []string
	failed := map[string]*afspec.EvidenceRun{}
	judged := map[string]bool{}
	for _, e := range entries {
		for _, t := range e.Tests {
			if judged[t] {
				continue
			}
			judged[t] = true
			status := ran.status[t]
			switch {
			case failedBefore[t] != nil:
				failed[t], runs.kept = failedBefore[t], true
			case exempt[t] || integration:
				if status != evidence.Pass && status != evidence.Fail {
					faults = append(faults, statusFault(t, status)+" (a test that need not fail first must still pass or fail)")
				}
			case status == evidence.Fail:
				failed[t], runs.fresh = ran.failingRun(), true
			default:
				faults = append(faults, statusFault(t, status))
			}
		}
	}
	if len(faults) > 0 {
		return nil, failingRuns{}, &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
			Message: fmt.Sprintf("%s: the evidence of task %d is refused, and nothing was written: %s", name, task.Id, strings.Join(faults, "; "))}
	}
	out := make([]afspec.EvidenceEntry, len(entries))
	for i, e := range entries {
		out[i] = afspec.EvidenceEntry{Covers: *e.Covers, NoRed: e.NoRed, ChangedAfterRed: e.ChangedAfterRed}
		for _, f := range e.files() {
			red := hashes[f]
			if kept, ok := before.of[*e.Covers][f]; ok && bound[i] && e.ChangedAfterRed != nil {
				red = kept
			}
			out[i].Files = append(out[i].Files, afspec.EvidenceFile{Path: f, Red: red})
		}
		for _, t := range e.Tests {
			out[i].Tests = append(out[i].Tests, afspec.EvidenceTest{Test: t, Failed: failed[t]})
		}
	}
	return out, runs, nil
}

// statusFault says what is wrong with a test that should have failed and has
// the status it has.
func statusFault(test string, status evidence.Status) string {
	switch status {
	case evidence.Pass:
		return fmt.Sprintf("%s is pass: it passes without the implementation; if the behaviour already existed, give its entry no_red with the reason", test)
	case evidence.Error:
		return fmt.Sprintf("%s is error: a build or collection failure, or a test command that failed before it reported the test, is not a failing test", test)
	}
	return fmt.Sprintf("%s is %s", test, status)
}
