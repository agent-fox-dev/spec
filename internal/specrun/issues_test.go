package specrun

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// openItemOf is an open item of a result, of the kind and titled title, with
// a defect's severity, an awaits item's package or an ADR in extra.
func openItemOf(kind, title string, extra map[string]any) map[string]any {
	it := map[string]any{"kind": kind, "title": title, "missing": "the missing " + title, "why": "the reason for " + title,
		"ids": []any{"REQ-1.1", "PATH-1"}, "evidence": []any{"calc.go:" + title}, "closes": "what closes " + title}
	for k, v := range extra {
		it[k] = v
	}
	return it
}

// withOpenItems is the writes of an implementing result that finished with
// the open items.
func withOpenItems(items ...map[string]any) map[string]any {
	return map[string]any{"outcome": "complete_with_open_items", "open_items": items}
}

// The open items of the implementing result and of every rework result
// become one issue each, an item two results hold filed once: titled for the
// package, labelled for its kind, the package, a defect's severity and an
// awaits item's package, and saying what the item says and the merge.
func TestIssues_OpenOneIssuePerOpenItemOfALanding(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	// The packages the awaits items wait for, still to come.
	f.addPackage(t, "03_c", "03", "pending")
	f.addPackage(t, "04_d", "04", "pending")
	untested := openItemOf("untested", "an untested branch", nil)
	defect := openItemOf("defect", "a wrong sum", map[string]any{"severity": "correctness"})
	awaits3 := openItemOf("awaits", "the wiring for 03", map[string]any{"awaits": "03"})
	deviation := openItemOf("deviation", "a renamed flag", map[string]any{"adr": "docs/adr/09-rename-the-flag.md"})
	awaits4 := openItemOf("awaits", "the wiring for 04", map[string]any{"awaits": "04"})
	f.plans(t, map[string]any{
		"runs":   []any{implementing(0, withOpenItems(untested, defect, awaits3), "done", "push")},
		"review": []any{reviewing(reviewFinding("f1", true, "REQ-1.1")), reviewing(reviewFinding("f2", true, "REQ-1.2")), reviewing()},
		"rework": []any{
			reworking(map[string]any{"open_items": []any{untested, deviation}}, "commit", "push"),
			reworking(map[string]any{"open_items": []any{awaits4}}, "commit", "push")}})
	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
		t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	merge := f.originTip(t, "main")
	want := map[string][]string{
		"an untested branch": {"af:from-01", "af:untested"},
		"a wrong sum":        {"af:defect", "af:from-01", "af:severity-correctness"},
		"the wiring for 03":  {"af:awaits", "af:awaits-03", "af:from-01"},
		"a renamed flag":     {"af:deviation", "af:from-01"},
		"the wiring for 04":  {"af:awaits", "af:awaits-04", "af:from-01"},
	}
	items := map[string]map[string]any{}
	for _, it := range []map[string]any{untested, defect, awaits3, deviation, awaits4} {
		items[it["title"].(string)] = it
	}
	if len(f.forge.issues) != len(want) {
		t.Fatalf("the forge holds %d issues; want %d, one per title", len(f.forge.issues), len(want))
	}
	for _, is := range f.forge.issues {
		title, ok := strings.CutPrefix(is.Title, "01_a: ")
		if !ok || want[title] == nil {
			t.Errorf("issue %q; want a title of an item after 01_a: ", is.Title)
			continue
		}
		labels := slices.Sorted(slices.Values(is.Labels))
		if !slices.Equal(labels, want[title]) {
			t.Errorf("issue %q is labelled %v; want %v", is.Title, labels, want[title])
		}
		it := items[title]
		says := []string{it["missing"].(string), it["why"].(string), "REQ-1.1", "PATH-1", "calc.go:" + title, it["closes"].(string), merge}
		if adr, ok := it["adr"].(string); ok {
			says = append(says, adr)
		}
		for _, part := range says {
			if !strings.Contains(is.Body, part) {
				t.Errorf("the body of %q does not say %q:\n%s", is.Title, part, is.Body)
			}
		}
	}
}

// An item already filed, an open issue of its title, is not filed again:
// the title names the package, and the label rules give the issue the
// af:from-NN it may lack. An item whose issue is closed is filed again.
func TestIssues_OpenNoSecondIssueForAnItemFiledAlready(t *testing.T) {
	for name, tc := range map[string]struct {
		state  string
		labels []string
		opened bool
	}{
		"open, of the package":     {"open", []string{"af:untested", "af:from-01"}, false},
		"closed, of the package":   {"closed", []string{"af:untested", "af:from-01"}, true},
		"open, without af:from-01": {"open", []string{"af:untested"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			const title = "01_a: an untested branch"
			f.forge.add(title, tc.state, tc.labels...)
			f.plan(t, implementing(0, withOpenItems(openItemOf("untested", "an untested branch", nil)), "done", "push"))
			if env, code, stderr := runMain(t, "--max", "1"); code != 0 {
				t.Fatalf("code %d, error %+v\n%s", code, env.Error, stderr)
			}
			created := 0
			for _, c := range f.forge.writes() {
				if strings.HasPrefix(c, "CreateIssue ") {
					created++
				}
			}
			if want := map[bool]int{true: 1, false: 0}[tc.opened]; created != want {
				t.Errorf("%d issues created; want %d", created, want)
			}
			n := 0
			for _, is := range f.forge.issues {
				if is.Title == title && is.State == "open" && slices.Contains(is.Labels, "af:from-01") {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%d open issues of the item carry af:from-01; want one", n)
			}
		})
	}
}

// An issue the forge refuses stops the loop at stage forge once the landing
// is recorded; the items still owed are kept in the state with their
// package, and the next start files them before it starts anything.
func TestIssues_OpenAtTheNextStartTheItemsTheForgeRefused(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	titles := []string{"the first item", "the second item", "the third item"}
	var items []map[string]any
	for _, title := range titles {
		items = append(items, openItemOf("untested", title, nil))
	}
	f.plan(t, implementing(0, withOpenItems(items...), "done", "push"), land(0))
	f.forge.failAt["CreateIssue"] = 2
	env, code, stderr := runMain(t, "--max", "2")
	if code != 1 || env.Error == nil || env.Error.Stage != "forge" {
		t.Fatalf("code %d, error %+v; want a stop at stage forge\n%s", code, env.Error, stderr)
	}
	if lines := f.ledgerLines(t); len(lines) != 1 || lines[0]["subject"] != "01_a" || lines[0]["outcome"] != "landed" {
		t.Errorf("ledger %v; want 01_a landed", lines)
	}
	var st struct {
		OwedIssues []struct {
			Package string `json:"package"`
			Item    struct {
				Title string `json:"title"`
			} `json:"item"`
		} `json:"owed_issues"`
	}
	b, err := os.ReadFile(f.statePath())
	if err != nil || json.Unmarshal(b, &st) != nil {
		t.Fatalf("the state %s: %v", b, err)
	}
	var owed []string
	for _, o := range st.OwedIssues {
		owed = append(owed, o.Package+" "+o.Item.Title)
	}
	if want := []string{"01_a the second item", "01_a the third item"}; !slices.Equal(owed, want) {
		t.Errorf("owed_issues %v; want %v", owed, want)
	}

	delete(f.forge.failAt, "CreateIssue")
	env, code, stderr = runMain(t, "--max", "1")
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "02_b" {
		t.Fatalf("the next start: code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	for _, title := range titles {
		n := 0
		for _, is := range f.forge.issues {
			if is.Title == "01_a: "+title {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d issues of %q; want one", n, title)
		}
	}
	b, _ = os.ReadFile(f.statePath())
	st.OwedIssues = nil
	if err := json.Unmarshal(b, &st); err != nil || len(st.OwedIssues) != 0 {
		t.Errorf("the state still owes %v (%v)", st.OwedIssues, err)
	}
	if at := f.forge.startsAtCreate; len(at) == 0 || at[len(at)-1] != 2 {
		t.Errorf("sessions started at each CreateIssue %v; want the last one before 02_b's session, after 01_a's two", at)
	}
}
