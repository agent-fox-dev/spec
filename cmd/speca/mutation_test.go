package main

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// The changed lines of a file are those of the file as it is that a line diff
// from what it was marks as added or replaced; every line of a new file.
func TestChangedLines_AreTheAddedAndReplacedLines(t *testing.T) {
	t.Parallel()
	const absent = "absent"
	for name, tc := range map[string]struct {
		before, after string
		want          []int
	}{
		"a new file":                {absent, "a\nb\nc\n", []int{1, 2, 3}},
		"a line replaced":           {"a\nb\nc\n", "a\nB\nc\n", []int{2}},
		"a line added":              {"a\nc\n", "a\nb\nc\n", []int{2}},
		"a line removed":            {"a\nb\nc\n", "a\nc\n", nil},
		"nothing":                   {"a\nb\n", "a\nb\n", nil},
		"lines added at the end":    {"a\n", "a\nb\nc\n", []int{2, 3}},
		"two places":                {"a\nb\nc\nd\n", "A\nb\nc\nD\n", []int{1, 4}},
		"only the white space":      {"a\nb\n", "a\n b\n", []int{2}},
		"a line that reads as a @@": {"a\n", "a\n@@ -1 +9 @@\n", []int{2}},
		"a file with a NUL byte":    {"a\x00\nb\n", "a\x00\nB\n", []int{2}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			before, after := "", filepath.Join(dir, "after")
			if tc.before != absent {
				before = filepath.Join(dir, "before")
				writeFile(t, before, tc.before)
			}
			writeFile(t, after, tc.after)
			got, err := changedLines(before, after)
			if err != nil {
				t.Fatal(err)
			}
			if lines := slices.Sorted(maps.Keys(got)); !slices.Equal(lines, tc.want) {
				t.Errorf("changed lines %v; want %v", lines, tc.want)
			}
		})
	}
}

// The caller's git environment does not widen the changed lines.
func TestChangedLines_IgnoreTheCallersDiffOptions(t *testing.T) {
	t.Setenv("GIT_DIFF_OPTS", "--unified=3")
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before"), filepath.Join(dir, "after")
	writeFile(t, before, "a\nb\nc\nd\ne\n")
	writeFile(t, after, "a\nb\nC\nd\ne\n")
	got, err := changedLines(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if lines := slices.Sorted(maps.Keys(got)); !slices.Equal(lines, []int{3}) {
		t.Errorf("changed lines %v; want 3 alone", lines)
	}
}
