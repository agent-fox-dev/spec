package prddoc

import (
	"path/filepath"
	"slices"
	"testing"
)

// complete is a document that lacks nothing the checklist asks for: an
// intent, goals, non-goals, background, a requirement area with a flow, and
// decisions that are all settled.
func complete() *Document {
	return document(
		Section{ID: "intent", Kind: "intent", Text: "Why the work is worth doing."},
		Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "one-call", Text: "One call."}}},
		Section{ID: "non-goals", Kind: "non_goals", Items: []Item{{ID: "no-app", Text: "No app."}}},
		Section{ID: "background", Kind: "background", Text: "What is there today."},
		Section{ID: "requirements", Kind: "requirements", Items: []Item{
			{ID: "check", Title: "Check", Text: "It checks.", Tag: "flow"},
		}},
		Section{ID: "decisions", Kind: "decisions", Items: []Item{
			{ID: "json", Title: "JSON is the source", State: "settled"},
		}},
	)
}

// checkOptions are the options of a check of a document in a repository of
// its own, with nothing beside the document.
func checkOptions(t *testing.T) CheckOptions {
	t.Helper()
	root := t.TempDir()
	return CheckOptions{
		File:     filepath.Join(root, ".specs", "prd", "10-doc.prd.json"),
		Root:     root,
		SpecsDir: filepath.Join(root, ".specs"),
	}
}

// lineOf is the line id of cl; the test fails when cl has none.
func lineOf(t *testing.T, cl Checklist, id string) Line {
	t.Helper()
	for _, l := range cl.Lines {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("the checklist has no line %s: %+v", id, cl.Lines)
	return Line{}
}

// assertLine checks the outcome of one line: passed with no about, or failed
// with exactly about.
func assertLine(t *testing.T, l Line, passed bool, about []string) {
	t.Helper()
	if l.Passed != passed {
		t.Errorf("%s: passed %v; want %v (about %q)", l.ID, l.Passed, passed, l.About)
	}
	if !slices.Equal(l.About, about) {
		t.Errorf("%s: about %q; want %q", l.ID, l.About, about)
	}
}

// Ready says whether the document can be handed to the spec step: exactly
// when the three must lines passed, whatever the should lines say.
func TestCheck_ReadyExactlyWhenTheMustLinesPass(t *testing.T) {
	onlyShouldFail := complete()
	onlyShouldFail.Sections = slices.DeleteFunc(onlyShouldFail.Sections, func(s Section) bool { return s.Kind == "goals" })
	onlyShouldFail.Sections[3].Items[0].Suggested = true // the requirement item

	noIntent := complete()
	noIntent.Sections = noIntent.Sections[1:]

	openDecision := complete()
	openDecision.Sections[5].Items[0].State = "open"

	duplicate := complete()
	duplicate.Sections[1].Items[0].ID = "no-app"

	allThree := complete()
	allThree.Sections = allThree.Sections[1:]
	allThree.Sections[4].Items[0].State = "open"
	allThree.Sections[0].Items[0].ID = "no-app"

	for _, tc := range []struct {
		name  string
		doc   *Document
		ready bool
	}{
		{"a complete document", complete(), true},
		{"only should lines fail: no goals, something suggested, no render", onlyShouldFail, true},
		{"no intent", noIntent, false},
		{"an open decision", openDecision, false},
		{"a duplicated id", duplicate, false},
		{"all three must lines fail", allThree, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cl := Check(tc.doc, checkOptions(t))
			if cl.Ready != tc.ready {
				t.Errorf("ready %v; want %v (lines %+v)", cl.Ready, tc.ready, cl.Lines)
			}
			must := lineOf(t, cl, "intent").Passed && lineOf(t, cl, "no_open_decisions").Passed && lineOf(t, cl, "ids_resolve").Passed
			if cl.Ready != must {
				t.Errorf("ready %v, but the must lines passed: %v", cl.Ready, must)
			}
		})
	}
}

// The intent line passes exactly when a section of kind intent has a text
// with a character that is not white space; items do not count.
func TestCheck_PassesIntentOnlyForNonBlankText(t *testing.T) {
	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
	}{
		{"an intent section with a paragraph", document(Section{ID: "intent", Kind: "intent", Text: "Why."}), true},
		{"no intent section", document(Section{ID: "goals", Kind: "goals", Text: "Goals."}), false},
		{"an intent section without text", document(Section{ID: "intent", Kind: "intent"}), false},
		{"an intent text of white space", document(Section{ID: "intent", Kind: "intent", Text: " \n\t"}), false},
		{"an intent section with items and no text", document(Section{ID: "intent", Kind: "intent",
			Items: []Item{{ID: "why", Text: "Why."}}}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var about []string
			if !tc.passed {
				about = []string{"intent"}
			}
			l := lineOf(t, Check(tc.doc, checkOptions(t)), "intent")
			assertLine(t, l, tc.passed, about)
			if l.Level != LevelMust {
				t.Errorf("level %q; want %q", l.Level, LevelMust)
			}
		})
	}
}

// The no_open_decisions line fails on every decision whose state is open,
// naming each in list order; settled, provisional and stateless ones pass.
func TestCheck_ReportsTheOpenDecisionsInListOrder(t *testing.T) {
	decisions := func(states ...string) *Document {
		items := make([]Item, len(states))
		for i, s := range states {
			items[i] = Item{ID: string(rune('a' + i)), Title: "A decision", State: s}
		}
		return document(Section{ID: "intent", Kind: "intent", Text: "Why."},
			Section{ID: "decisions", Kind: "decisions", Items: items})
	}
	example, err := Load(filepath.Join("..", "specification", "examples", "05-push-a-workspace-branch-to-the-forge.prd.json"))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		about  []string
	}{
		{"no decisions section", document(Section{ID: "intent", Kind: "intent", Text: "Why."}), true, nil},
		{"settled, provisional or without state", decisions("settled", "provisional", ""), true, nil},
		{"one open among three", decisions("settled", "open", "provisional"), false, []string{"b"}},
		{"two open", decisions("open", "settled", "open"), false, []string{"a", "c"}},
		{"the example document", example, false, []string{"deadline", "event-outcomes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(tc.doc, checkOptions(t)), "no_open_decisions")
			assertLine(t, l, tc.passed, tc.about)
			if l.Level != LevelMust {
				t.Errorf("level %q; want %q", l.Level, LevelMust)
			}
		})
	}
}

// Section ids and item ids, nested ones included, are one id space: the
// ids_resolve line fails on an id that occurs twice and on a ref to an item,
// a covers entry or an after entry that names no id, naming each fault once,
// the duplicates first, each group in document order. A ref to a file is no
// id lookup.
func TestCheck_ResolvesIDsInOneIDSpace(t *testing.T) {
	intent := Section{ID: "intent", Kind: "intent", Text: "Why."}
	requirements := func(items ...Item) Section {
		return Section{ID: "requirements", Kind: "requirements", Items: items}
	}
	split := func(items ...Item) Section { return Section{ID: "split", Kind: "split", Items: items} }

	for _, tc := range []struct {
		name   string
		doc    *Document
		passed bool
		about  []string
	}{
		{"unique ids, and refs, covers and after that resolve", document(intent,
			requirements(Item{ID: "read", Text: "Read.", Items: []Item{{ID: "parse", Text: "Parse."}},
				Refs: []Ref{{To: "item", Target: "parse"}, {To: "item", Target: "intent"}}}),
			split(Item{ID: "first", Text: "First.", Covers: []string{"read"}},
				Item{ID: "second", Text: "Second.", After: []string{"first"}})), true, nil},
		{"two items with one id in different sections", document(intent,
			Section{ID: "goals", Kind: "goals", Items: []Item{{ID: "cli", Text: "A goal."}}},
			requirements(Item{ID: "cli", Text: "The command."})), false, []string{"cli"}},
		{"an id three times is named once", document(intent,
			requirements(Item{ID: "cli", Text: "One."}, Item{ID: "cli", Text: "Two."}, Item{ID: "cli", Text: "Three."})),
			false, []string{"cli"}},
		{"a nested item with its parent's id", document(intent,
			requirements(Item{ID: "read", Text: "Read.", Items: []Item{{ID: "read", Text: "Again."}}})),
			false, []string{"read"}},
		{"an item with a section's id", document(intent,
			requirements(Item{ID: "intent", Text: "Read."})), false, []string{"intent"}},
		{"a ref to an item that is gone", document(intent,
			requirements(Item{ID: "read", Text: "Read.", Refs: []Ref{{To: "item", Target: "gone"}}})),
			false, []string{"gone"}},
		{"covers naming an item that is gone", document(intent,
			requirements(Item{ID: "read", Text: "Read."}),
			split(Item{ID: "first", Text: "First.", Covers: []string{"read", "gone"}})), false, []string{"gone"}},
		{"after naming a part that is gone", document(intent,
			split(Item{ID: "first", Text: "First.", After: []string{"gone"}})), false, []string{"gone"}},
		{"a ref to a file whose target is no id", document(intent,
			requirements(Item{ID: "read", Text: "Read.", Refs: []Ref{{To: "file", Target: "afspec/load.go"}}})),
			true, nil},
		{"each fault once, the duplicates first, each group in document order", document(intent,
			requirements(
				Item{ID: "x", Text: "X.", Refs: []Ref{{To: "item", Target: "late"}}},
				Item{ID: "y", Text: "Y.", Items: []Item{{ID: "x", Text: "X again.", Refs: []Ref{{To: "item", Target: "early"}}}}},
				Item{ID: "y", Text: "Y again.", Refs: []Ref{{To: "item", Target: "late"}}}),
			split(Item{ID: "first", Text: "First.", Covers: []string{"early", "x"}, After: []string{"never"}})),
			false, []string{"x", "y", "late", "early", "never"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := lineOf(t, Check(tc.doc, checkOptions(t)), "ids_resolve")
			assertLine(t, l, tc.passed, tc.about)
			if l.Level != LevelMust {
				t.Errorf("level %q; want %q", l.Level, LevelMust)
			}
		})
	}
}
